// Package team is Paddock's cross-vendor agent team layer on top of agentd
// (docs/CONCEPTS.md, docs/AGENTS.md):
//
//   - the unified session store (internal/store) fed from agentd's events:
//     conversation trees, sub-agent nodes, usage, deliverables;
//   - the team bus: the `paddock` MCP server every session gets (served by
//     internal/mcpbus, executed here) — messages, inboxes, delegate,
//     consult, report, share, present, web, image and vision tools;
//   - team orchestration: teams for tasks from templates, lead prompts,
//     workers spawned by delegate, status for the board;
//   - conversation operations: fork, split, handoff, rewind, merge;
//   - HTTP endpoints added to agentd's API (see api.go).
//
// Attach installs a Hub on an agentd.Manager as its Extension.
package team

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/browser"
	"paddock/internal/mcpbus"
	"paddock/internal/netproxy"
	"paddock/internal/store"
)

// Options configure a Hub.
type Options struct {
	// Home is Paddock's directory; the database is Home/paddock.db.
	Home string
	// URL is agentd's API base URL the `paddock` MCP servers call back
	// (e.g. http://127.0.0.1:3536). Empty: the Hub serves the API on a
	// loopback port of its own when the first session needs it.
	URL string
	// MCPCommand and MCPArgs start the `paddock` MCP server; default this
	// executable with "mcp-bus". MCPEnv is added to its environment.
	MCPCommand string
	MCPArgs    []string
	MCPEnv     []string
	// Browser gives sessions run on this machine Paddock's own browser
	// (internal/browser) driven through Playwright MCP, unless its settings
	// in Home turn it off: added to a conversation when its agent first
	// uses it (browserSpec). BrowserCommand and BrowserArgs start
	// Playwright MCP's server; default this executable with "mcp-browser".
	Browser        bool
	BrowserCommand string
	BrowserArgs    []string
	// Gateway is Paddock's gateway (http://127.0.0.1:3535) used for
	// summaries, vision and image generation.
	Gateway string
	// Models used through the gateway; empty picks defaults (see llm.go).
	CheapModel, VisionModel, ImageModel string
	// Search backs web_search; nil picks one from the environment.
	Search Searcher
	HTTP   *http.Client
	Log    *slog.Logger
}

// Hub is the team layer of one agentd.
type Hub struct {
	// progress is the workflow engine's live runs' place by team
	// (SetProgress; the snapshot's Task.Step/Of).
	progress atomic.Pointer[func() map[string][2]int]
	// plans is the workflow engine's rules for the Secretary's plan
	// tools (SetPlans; secretary_plan_tools.go); tzMu guards 我的时区.
	plans atomic.Pointer[PlanRules]
	tzMu  sync.Mutex

	m           *agentd.Manager
	db          *store.Store
	opts        Options
	log         *slog.Logger
	secret      []byte
	consultSync time.Duration

	// hold keeps the importer from processing events while a session is
	// being created and linked (so its first events see its team row).
	hold sync.Mutex
	// inboxMu makes taking a session's unread messages atomic.
	inboxMu  sync.Mutex
	memberMu sync.Mutex // serializes completion with reassignment

	qmu sync.Mutex
	// escalated: approvals an answerer sent on to the person.
	escMu     sync.Mutex
	escalated map[string]bool
	qcond     *sync.Cond
	queue     []agentd.Event
	closed    bool
	done      chan struct{}

	mu          sync.Mutex
	state       map[string]*ingestState
	prefix      map[string][]string        // session -> context for its next prompt
	waiters     map[string][]chan struct{} // recipient -> wait_for_message calls
	teamSubs    map[string]map[chan store.TeamEvent]struct{}
	teamStreams sync.WaitGroup
	closeOnce   sync.Once
	closeErr    error
	caps        map[string]bool // session -> agent can session/load
	url         string
	ln          net.Listener

	// machinesFn lists the machines agents run on (SetMachines).
	machinesFn func() []Machine

	// Background work (name generation) runs under ctx and is waited for
	// on Close; nameMu serializes renames so names stay unique.
	ctx    context.Context
	cancel context.CancelFunc
	bg     sync.WaitGroup
	nameMu sync.Mutex
	// sideMu serializes what starts, continues and ends side threads
	// (side.go); reaped closes when their reaper has stopped.
	sideMu sync.Mutex
	reaped chan struct{}
	// reclaimed closes when the idle stop's loop has stopped (reclaim.go).
	reclaimed chan struct{}
	// housekept closes when the housekeeping loop has stopped (housekeep.go).
	housekept chan struct{}
	sec       *secretarySvc
	reviews   *reviewSvc
	splits    *splitSvc
	// adv serializes the consultations of each team's advisor (team id →
	// *sync.Mutex) and advRec its records (advisor.go).
	adv sync.Map
	// dlv records, lists and serves deliverables (deliverables_svc.go).
	dlv           *deliverablesSvc
	advRec        sync.Mutex
	deadlineRisks atomic.Pointer[func() []AttentionItem]
}

// Attach opens the store, installs the Hub on m and imports any agentd
// sessions not yet in the store.
func Attach(m *agentd.Manager, opts Options) (*Hub, error) {
	if opts.Home == "" {
		return nil, errors.New("team: no home directory")
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.HTTP == nil {
		opts.HTTP = netproxy.Client(10 * time.Minute) // web_fetch, web_search: this machine's proxy
	}
	if opts.MCPCommand == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		opts.MCPCommand, opts.MCPArgs = exe, []string{"mcp-bus"}
	}
	if opts.Browser && opts.BrowserCommand == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		opts.BrowserCommand, opts.BrowserArgs = exe, []string{"mcp-browser"}
	}
	if opts.Search == nil {
		opts.Search = DefaultSearcher(opts.HTTP)
	}
	db, err := store.Open(filepath.Join(opts.Home, "paddock.db"))
	if err != nil {
		return nil, err
	}
	secret, err := db.Secret()
	if err != nil {
		db.Close()
		return nil, err
	}
	h := &Hub{m: m, db: db, opts: opts, log: opts.Log, secret: secret, consultSync: defaultConsultSync, done: make(chan struct{}),
		state: map[string]*ingestState{}, prefix: map[string][]string{}, waiters: map[string][]chan struct{}{},
		teamSubs: map[string]map[chan store.TeamEvent]struct{}{}, caps: map[string]bool{}, url: opts.URL}
	h.qcond = sync.NewCond(&h.qmu)
	h.dlv = newDeliverablesSvc(h)
	h.sec = newSecretarySvc(h)
	h.reviews = newReviewSvc(h)
	h.splits = newSplitSvc(h)
	h.ctx, h.cancel = context.WithCancel(context.Background())
	m.Extend(h)
	m.SetPromptHook(h.sec.withSecretaryNote)
	m.SetRules(db)                        // approval rules live in the Hub's store
	m.SetWorktreeSetup(h.setupCommandFor) // wtlife.go: a project's setup command
	m.SetHidden(func() map[string]bool {
		ids, _ := db.Hidden()
		out := make(map[string]bool, len(ids))
		for _, id := range ids {
			out[id] = true
		}
		return out
	})
	h.reconcileEnded()
	h.sweepEmptyTeams() // emptyteams.go: failed starts before 0.0.9
	h.tidyHandoffs()    // handoff.go: hand-offs recorded before 0.0.7
	go h.run()
	go h.sweep()
	h.reaped = make(chan struct{})
	go h.reapSides()
	h.reclaimed = make(chan struct{})
	go h.reclaimLoop() // reclaim.go: idle members stop
	h.housekept = make(chan struct{})
	go h.housekeepLoop() // housekeep.go: old worktrees, temporary files
	go h.sec.briefLoop() // secretary.go; Close waits for it (sec.stopped)
	return h, nil
}

// reconcileEnded corrects the conversations a killed agentd left as live:
// a session still recorded idle or running that agentd, now starting
// fresh, knows is not running is exited (the list shows it as needing
// Resume, not as idle). A normal quit records stopped itself.
func (h *Hub) reconcileEnded() {
	metas, err := h.m.Sessions()
	if err != nil {
		return
	}
	for _, meta := range metas {
		if meta.Status != agentd.StatusExited {
			continue
		}
		if row, err := h.db.Session(meta.ID); err != nil || row.Status == agentd.StatusExited {
			continue
		}
		switch row, _ := h.db.Session(meta.ID); row.Status {
		case agentd.StatusStarting, agentd.StatusIdle, agentd.StatusRunning, agentd.StatusWaiting:
			_, _ = h.db.UpdateSession(meta.ID, func(x *store.Session) { x.Status = agentd.StatusExited })
		}
	}
}

// sweep regularly hands unread messages to idle agents that are not
// waiting for them (catches messages that arrived as a turn ended).
func (h *Hub) sweep() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-h.done:
			return
		case <-t.C:
		}
		list, err := h.db.UnreadRecipients()
		if err != nil {
			continue
		}
		for _, id := range list {
			if id == store.ToHuman {
				continue
			}
			h.mu.Lock()
			waiting := len(h.waiters[id]) > 0
			h.mu.Unlock()
			if meta, err := h.m.Session(id); !waiting && err == nil && meta.Status == agentd.StatusIdle {
				h.nudge(id)
			} else if !waiting {
				h.resumeIdle(id) // stopped for being idle: up again for its messages
			}
		}
	}
}

// Store is the Hub's database.
func (h *Hub) Store() *store.Store { return h.db }

// Close stops the importer and closes the store. Close the Manager first.
func (h *Hub) Close() error {
	h.closeOnce.Do(func() {
		h.closeErr = h.close()
	})
	return h.closeErr
}

func (h *Hub) close() error {
	h.mu.Lock()
	for _, subs := range h.teamSubs {
		for live := range subs {
			close(live)
		}
	}
	h.teamSubs = nil
	h.mu.Unlock()
	h.qmu.Lock()
	h.closed = true
	h.qcond.Broadcast()
	h.qmu.Unlock()
	<-h.done
	h.cancel()
	h.teamStreams.Wait()
	h.bg.Wait()
	<-h.sec.stopped
	<-h.reaped
	<-h.reclaimed
	<-h.housekept
	h.mu.Lock()
	if h.ln != nil {
		h.ln.Close()
	}
	h.mu.Unlock()
	return h.db.Close()
}

// ---- agentd.Extension ----

// Event queues an agentd event for the importer (never blocks).
func (h *Hub) Event(e agentd.Event) {
	h.qmu.Lock()
	if !h.closed {
		h.queue = append(h.queue, e)
		h.qcond.Signal()
	}
	h.qmu.Unlock()
}

// Flush waits until every event queued so far has been processed (an
// event leaves the queue only once handled).
func (h *Hub) Flush() {
	for {
		h.qmu.Lock()
		n := len(h.queue)
		h.qmu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (h *Hub) run() {
	defer close(h.done)
	h.importAll()
	for {
		h.qmu.Lock()
		for len(h.queue) == 0 && !h.closed {
			h.qcond.Wait()
		}
		if len(h.queue) == 0 && h.closed {
			h.qmu.Unlock()
			return
		}
		e := h.queue[0]
		h.qmu.Unlock()
		h.hold.Lock()
		h.ingest(e)
		h.hold.Unlock()
		h.qmu.Lock()
		h.queue = h.queue[1:]
		h.qmu.Unlock()
	}
}

// MCPServers gives every session the `paddock` MCP server, but side
// threads.
func (h *Hub) MCPServers(meta agentd.Meta) []acp.McpServer {
	if meta.SideOf != "" || meta.Role == agentd.RoleAdvisor {
		// A side thread is not of the team, and only reads (side.go); an
		// advisor only reads and advises, and is given what it needs with
		// each consultation (advisor.go).
		return nil
	}
	url, err := h.baseURL()
	if err != nil {
		h.log.Warn("team bus unavailable", "err", err)
		return nil
	}
	env := []acp.EnvVariable{
		{Name: mcpbus.EnvURL, Value: url},
		{Name: mcpbus.EnvSession, Value: meta.ID},
		{Name: mcpbus.EnvToken, Value: h.token(meta.ID)},
	}
	for _, kv := range h.opts.MCPEnv {
		k, v, _ := strings.Cut(kv, "=")
		env = append(env, acp.EnvVariable{Name: k, Value: v})
	}
	if mcpbus.OwnWeb(meta.Agent) {
		env = append(env, acp.EnvVariable{Name: mcpbus.EnvWeb, Value: "own"})
	}
	if meta.Role == agentd.RoleSecretary {
		// The secretary's own tools (secretary.go), and no browser.
		env = append(env, acp.EnvVariable{Name: mcpbus.EnvRole, Value: agentd.RoleSecretary})
		return []acp.McpServer{{Name: "paddock", Command: h.opts.MCPCommand, Args: h.opts.MCPArgs, Env: env}}
	}
	if spec, ok := h.browserSpec(meta); ok {
		b, _ := json.Marshal(spec)
		env = append(env, acp.EnvVariable{Name: mcpbus.EnvBrowser, Value: string(b)})
		if meta.Browser == "" {
			_ = h.m.SetBrowser(meta.ID, agentd.BrowserReady)
		}
	} else if meta.Browser != "" {
		_ = h.m.SetBrowser(meta.ID, "")
	}
	return []acp.McpServer{{Name: "paddock", Command: h.opts.MCPCommand, Args: h.opts.MCPArgs, Env: env}}
}

// browserSpec is how the `paddock` server of a session on this machine
// reaches the browser (sessions on nodes have none: the browser is this
// machine's). Its agent is given the browser's tools once it uses the
// browser (internal/mcpbus, browser.go): through the tools-changed
// notice when its program asks for the list again then, else through one
// tool that runs them by name.
func (h *Hub) browserSpec(meta agentd.Meta) (mcpbus.BrowserSpec, bool) {
	if !h.opts.Browser || meta.Node != "" || !browser.New(h.opts.Home).Settings.AgentsOn() {
		return mcpbus.BrowserSpec{}, false
	}
	if _, err := exec.LookPath("npx"); err != nil {
		h.log.Debug("no browser MCP server", "err", browser.ErrNoNode)
		return mcpbus.BrowserSpec{}, false
	}
	mode := mcpbus.BrowserProxy
	if a := agentcfg.Find(meta.Agent); a != nil && a.ToolsChanged {
		mode = mcpbus.BrowserTools
	}
	return mcpbus.BrowserSpec{Mode: mode, Command: append([]string{h.opts.BrowserCommand}, h.opts.BrowserArgs...),
		Env: []string{browser.EnvHome + "=" + h.opts.Home, browser.EnvSession + "=" + meta.ID}}, true
}

// PromptPrefix hands the agent what it should know before its next
// prompt: notes (rewinds, fork/handoff history) and unread team messages.
func (h *Hub) PromptPrefix(session string) string {
	h.mu.Lock()
	notes := h.prefix[session]
	delete(h.prefix, session)
	h.mu.Unlock()
	if msgs := h.takeUnread(session); msgs != "" {
		notes = append(notes, msgs)
	}
	return strings.Join(notes, "\n\n")
}

func (h *Hub) addPrefix(session, text string) {
	h.mu.Lock()
	h.prefix[session] = append(h.prefix[session], text)
	h.mu.Unlock()
}

// token proves a bus call comes from the session's own MCP server.
func (h *Hub) token(session string) string {
	mac := hmac.New(sha256.New, h.secret)
	mac.Write([]byte("bus:" + session))
	return hex.EncodeToString(mac.Sum(nil))[:40]
}

func (h *Hub) checkToken(session, tok string) bool {
	return session != "" && hmac.Equal([]byte(h.token(session)), []byte(tok))
}

// baseURL is where agentd's API is reachable from this machine.
func (h *Hub) baseURL() (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.url != "" {
		return h.url, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	h.ln = ln
	h.url = "http://" + ln.Addr().String()
	srv := &http.Server{Handler: h.m.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	return h.url, nil
}

// ---- team event stream ----

func (h *Hub) teamEvent(team, kind string, data any) {
	if team == "" {
		return
	}
	e, err := h.db.AddTeamEvent(team, kind, data)
	if err != nil {
		h.log.Warn("team event", "err", err)
		return
	}
	h.mu.Lock()
	for ch := range h.teamSubs[team] {
		select {
		case ch <- e:
		default:
			delete(h.teamSubs[team], ch)
			close(ch)
		}
	}
	h.mu.Unlock()
}

// TeamEvents streams a team's events after since, then live ones, until
// ctx ends or the Hub shuts down.
func (h *Hub) TeamEvents(ctx context.Context, team string, since int64) (<-chan store.TeamEvent, error) {
	h.mu.Lock()
	if h.teamSubs == nil {
		h.mu.Unlock()
		return nil, fmt.Errorf("hub is closed")
	}
	if _, err := h.db.Team(team); err != nil {
		h.mu.Unlock()
		return nil, fmt.Errorf("no team %s", team)
	}
	live := make(chan store.TeamEvent, 512)
	if h.teamSubs[team] == nil {
		h.teamSubs[team] = map[chan store.TeamEvent]struct{}{}
	}
	h.teamSubs[team][live] = struct{}{}
	h.teamStreams.Add(1)
	h.mu.Unlock()
	unsubscribe := func() {
		h.mu.Lock()
		if _, ok := h.teamSubs[team][live]; ok {
			delete(h.teamSubs[team], live)
			close(live)
		}
		h.mu.Unlock()
		h.teamStreams.Done()
	}
	past, err := h.db.TeamEvents(team, since)
	if err != nil {
		unsubscribe()
		return nil, err
	}
	out := make(chan store.TeamEvent)
	go func() {
		defer unsubscribe()
		defer close(out)
		last := since
		for _, e := range past {
			select {
			case out <- e:
				last = e.Seq
			case <-ctx.Done():
				return
			case <-h.ctx.Done():
				return
			}
		}
		for {
			select {
			case e, ok := <-live:
				if !ok {
					return
				}
				if e.Seq <= last {
					continue
				}
				select {
				case out <- e:
					last = e.Seq
				case <-ctx.Done():
					return
				case <-h.ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			case <-h.ctx.Done():
				return
			}
		}
	}()
	return out, nil
}
