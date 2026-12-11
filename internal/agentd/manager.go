// Package agentd runs agent sessions on this machine: it starts coding
// agents over ACP, keeps them running whether or not a client is
// connected, logs every event to disk, queues their permission requests
// for any client to answer, checkpoints their working trees and serves all
// of it over a local HTTP API (see Handler).
package agentd

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/worktree"
)

// DefaultListen is where agentd serves its API.
const DefaultListen = "127.0.0.1:3536"

// Options configure a Manager.
type Options struct {
	// Self is the executable that serves "acp-native" (Paddock's built-in
	// drivers); empty is this process's own.
	Self string
	// Home is Paddock's directory (config.Home()); sessions go under
	// Home/sessions and attachments under Home/attachments.
	Home string
	// Gateway is the gateway's base URL, e.g. http://127.0.0.1:3535: every
	// session's agent is pointed at it unless created with Direct (on a
	// node, the Hub's gateway through the uplink).
	Gateway string
	// Registry lists the agents; nil loads Home/agents.json over the
	// built-ins.
	Registry *Registry
	// WorktreeDir is the parent directory for session worktrees; empty
	// means <repo>/.paddock/worktrees.
	WorktreeDir string
	// Shell is the program a session's shell terminal runs (with
	// ShellArgs); default $SHELL (Unix) or PowerShell (Windows).
	Shell     string
	ShellArgs []string
	// Scrollback is how much recent output each terminal keeps for
	// viewers that attach later (default DefaultScrollback).
	Scrollback int
	// CheckoutDir is where projects are cloned on this machine when a
	// task is placed here without a checkout (default ~/paddock).
	CheckoutDir string
	Log         *slog.Logger
	// SignIn reads who Claude Code's default home is signed in as (nil:
	// not signed in); nil reads its state file (tests give their own).
	SignIn func() *SignIn
}

// Manager owns the sessions.
type Manager struct {
	opts     Options
	store    *Store
	att      *Attachments
	reg      *Registry
	installs installs // one-click installs of agents (install.go)
	log      *slog.Logger

	ext atomic.Pointer[Extension]
	// promptHook may rewrite the text of a prompt before it is delivered
	// (the Hub adds its pending notes to the secretary's next message).
	promptHook atomic.Pointer[func(id, text string) string]
	hidden     atomic.Pointer[func() map[string]bool] // SetHidden (dirs.go)
	nodesR     atomic.Pointer[NodeRouter]
	rules      atomic.Pointer[RuleStore]
	guard      *Guard
	fd         feed

	signIns signInCache // who Claude Code's default home is signed in as

	mu        sync.Mutex
	live      map[string]*Session
	approvals map[string]*Approval
	routes    []func(*http.ServeMux)
	terms     map[string]*Term // session + "/" + terminal name
	autoSeen  map[string]bool  // node approvals the Hub's rules have looked at
	views     viewers          // clients following sessions' events (idle.go)

	// starting counts sessions' start goroutines: Close waits for them, so
	// none writes a session's files after agentd has stopped. closed (under
	// saveMu, held for reading by every meta save) makes later saves of
	// sessions' goroutines still finishing (a turn's end, a mode change)
	// no-ops.
	starting sync.WaitGroup
	saveMu   sync.RWMutex
	closed   bool

	waitTimers []*time.Timer // allowance waits kept from before a restart (allowance.go)
}

// Extension adds to agentd from outside the package (the team bus in
// internal/team): MCP servers for each session, a feed of every event,
// context to put before a prompt, and more API routes.
type Extension interface {
	// MCPServers are added to the session's ACP session (new or loaded).
	MCPServers(meta Meta) []acp.McpServer
	// Event sees every event, in order for each session. It runs with the
	// session locked, so it must not block or call back into the session.
	Event(e Event)
	// PromptPrefix is text sent to the agent before the next prompt of a
	// session (e.g. a rewind note or unread team messages); "" for none.
	PromptPrefix(session string) string
	// Routes registers more endpoints on the API (Handler wraps them in
	// the same loopback-only check).
	Routes(mux *http.ServeMux)
}

// Extend installs x. Call it before creating or resuming sessions.
func (m *Manager) Extend(x Extension) { m.ext.Store(&x) }

func (m *Manager) extension() Extension {
	if p := m.ext.Load(); p != nil {
		return *p
	}
	return nil
}

// New makes a Manager. Sessions that were live when a previous agentd
// ended are marked exited; Resume brings them back.
func New(opts Options) (*Manager, error) {
	if opts.Home == "" {
		return nil, errors.New("agentd: no home directory")
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	store, err := NewStore(filepath.Join(opts.Home, "sessions"))
	if err != nil {
		return nil, err
	}
	reg := opts.Registry
	if reg == nil {
		if reg, err = LoadRegistry(opts.Home); err != nil {
			return nil, fmt.Errorf("agents.json: %w", err)
		}
	}
	m := &Manager{opts: opts, store: store, att: NewAttachments(filepath.Join(opts.Home, "attachments")), reg: reg, log: opts.Log,
		live: map[string]*Session{}, approvals: map[string]*Approval{}, terms: map[string]*Term{}, guard: NewGuard(opts.Home),
		autoSeen: map[string]bool{}}
	m.keepWaits()
	// What earlier versions wrote into the agents' own files and this one
	// no longer wants (Kimi's ask rules).
	if err := agentcfg.Upgrade(m.defaultsEnv()); err != nil {
		m.log.Warn("tidying the agents' files", "err", err)
	}
	return m, nil
}

// Agents lists the known agents.
func (m *Manager) Agents() []Agent {
	list := m.reg.List()
	d, _ := m.Defaults()
	reportedMu.Lock()
	rep := m.loadReported()
	reportedMu.Unlock()
	for i := range list {
		v, ok := d[list[i].ID]
		if ok {
			list[i].Defaults = &v
		}
		if r, ok := rep[reportedKey(list[i].ID, v.Driver)]; ok {
			list[i].Reported = &r
		}
		list[i].Tunable = agentcfg.Supports(list[i].ID, v.Driver)
		if claudeCode(list[i]) {
			list[i].UserDefaultMode = userClaudeDefaultMode()
		}
		// A program with no threshold of its own, whose sessions listed a
		// compact command: Paddock runs it between turns (autoCompact).
		if t := &list[i].Tunable; t.Compact == "" && !agentcfg.NativeCompact(list[i].ID) && list[i].Reported != nil && list[i].Reported.Compact != "" {
			t.Compact, t.CompactToggle, t.CompactVia = "percent", true, list[i].Reported.Compact
		}
	}
	return list
}

// CreateRequest starts a session.
type CreateRequest struct {
	Agent string `json:"agent"`
	// Dir is the project directory; default the current directory.
	Dir string `json:"dir,omitempty"`
	// Worktree gives the session its own git worktree and branch
	// (paddock/<session id>) made from Dir's repository.
	Worktree bool `json:"worktree,omitempty"`
	// Continues is the session whose work this one carries on (a
	// hand-off): working in that session's worktree (Dir), it is of the
	// same repository, worktree and branch.
	Continues string `json:"continues,omitempty"`
	Model     string `json:"model,omitempty"`
	// Mode is a permission mode (ask, edit, plan, auto, bypass) or the agent's
	// own mode id.
	Mode string `json:"mode,omitempty"`
	// Effort is the reasoning effort to select, when the agent offers it.
	// Empty model, mode and effort come from the agent's defaults
	// (defaults.json, see Defaults).
	Effort string `json:"effort,omitempty"`
	// Gateway is kept for older clients: every session goes through
	// Paddock's gateway unless Direct is set.
	Gateway bool `json:"gateway,omitempty"`
	// Direct lets the agent talk to its vendor itself (its own sign-in
	// and endpoints) instead of through Paddock's gateway.
	Direct bool `json:"direct,omitempty"`
	// Pool sends the session through the quota pool even when the
	// agent's default is Direct; Only holds it to one vendor's own
	// accounts through the gateway ("claude", "codex": Direct with
	// Switch). With none of Pool, Direct and Only the agent's default
	// decides (fillDefaults), and the request goes on to a node with the
	// one chosen, so the node does not decide again.
	Pool bool   `json:"pool,omitempty"`
	Only string `json:"only,omitempty"`
	// Env adds environment variables for the agent.
	Env map[string]string `json:"env,omitempty"`
	// AutoApprove answers every permission request with "allow once".
	AutoApprove bool   `json:"auto_approve,omitempty"`
	Title       string `json:"title,omitempty"`
	// Prompt, if set, is queued as the first message.
	Prompt *PromptRequest `json:"prompt,omitempty"`
	// Driver: "native" runs the agent through Paddock's built-in driver of
	// its own protocol instead of the ACP adapter ("" = the default).
	Driver string `json:"driver,omitempty"`
	// Base is the commit the worktree branches from (default HEAD), e.g.
	// a checkpoint when forking.
	Base string `json:"base,omitempty"`
	// LoadSession is an ACP session id of the same agent to load instead
	// of starting a new one (continues that conversation, when the agent
	// supports session/load).
	LoadSession string `json:"load_session,omitempty"`
	// Node is the machine to run on: a node's name, "auto" (the least
	// loaded machine that has the agent) or empty for this one.
	Node string `json:"node,omitempty"`
	// ID asks for this session id (the Hub picks ids for the sessions it
	// places on a node); empty makes a new one.
	ID string `json:"id,omitempty"`
	// MCP adds MCP servers to the session (kept for resumes). An empty
	// command means this executable.
	MCP []acp.McpServer `json:"mcp,omitempty"`
	// Settings are the agent's working settings (auto-compaction, limits,
	// more directories, instructions, its own options, extra environment
	// and arguments); nil takes the agent's defaults.
	Settings *agentcfg.Settings `json:"settings,omitempty"`
	// SideOf makes the session a side thread of that session (Meta.SideOf).
	SideOf string `json:"side_of,omitempty"`
	// Role is Meta.Role (RoleSecretary).
	Role string `json:"role,omitempty"`
}

// Create starts a session. It returns once the session is recorded; the
// agent starts in the background (watch the events for "ready").
func (m *Manager) Create(ctx context.Context, req CreateRequest) (Meta, error) {
	req = m.fillDefaults(req)
	if req.Direct && agentcfg.PoolRef(req.Agent, req.Model) {
		return Meta{}, errDirectPool(req.Agent, req.Model)
	}
	if !IsLocalNode(req.Node) {
		r := m.router()
		if r == nil {
			return Meta{}, errNoNodes
		}
		node, err := r.Pick(req.Node, req.Agent)
		if err != nil {
			return Meta{}, err
		}
		if node != "" {
			return r.Create(ctx, node, req)
		}
	}
	id := newID()
	if req.ID != "" {
		if !validID(req.ID) {
			return Meta{}, fmt.Errorf("bad session id %q", req.ID)
		}
		if _, err := m.store.Load(req.ID); err == nil || m.get(req.ID) != nil {
			return Meta{}, fmt.Errorf("session %s exists", req.ID)
		}
		id = req.ID
	}
	a, ok := m.reg.Get(req.Agent)
	if !ok {
		return Meta{}, fmt.Errorf("unknown agent %q", req.Agent)
	}
	if a.GatewayOnly {
		return Meta{}, badRequest(fmt.Errorf("%s runs through its own gateway: Paddock wires it to the pool, but it cannot be run as a session here; use it from its own app", a.Name))
	}
	if err := m.unwired(a, !req.Direct && req.Only == ""); err != nil {
		return Meta{}, err
	}
	if wired := m.wiredPoolModel(a, !req.Direct && req.Only == ""); wired != "" {
		req.Model = wired
	}
	dir, err := acp.AbsDir(req.Dir)
	if err != nil {
		return Meta{}, err
	}
	// Bounded: a folder macOS holds while it asks at this machine (from
	// another device nobody sees the question) fails at once with why.
	if err := CheckDirSoon(dir); err != nil {
		return Meta{}, err
	}
	now := time.Now().UTC()
	meta := Meta{ID: id, MCP: req.MCP, Agent: a.ID, AgentName: a.Name, Icon: a.Icon, Dir: dir, Model: req.Model, Mode: req.Mode, Effort: req.Effort,
		Gateway: !req.Direct, Only: req.Only, AutoApprove: req.AutoApprove, Title: req.Title, Status: StatusStarting, Created: now, Updated: now, SideOf: req.SideOf, Role: req.Role}
	meta.TitleKept = req.Title != ""
	if req.Settings != nil && !req.Settings.IsZero() {
		meta.Settings = req.Settings
	}
	if req.SideOf != "" || req.Role == RoleSecretary || req.Role == RoleAdvisor {
		meta.AutoApprove = false // a side thread's requests are Paddock's to answer (decideSide)
	}
	if req.Driver == "native" && a.Native != "" {
		meta.Driver = "native"
	}
	if claudeCode(a) {
		meta.SignIn = m.currentSignIn() // who the conversation will belong to
	}
	if pm := normalizeFor(a, req.Mode); pm != "" {
		meta.PermissionMode, meta.Mode = pm, ""
	} else if req.Mode != "" {
		meta.PermissionMode = unifiedFor(a, req.Mode, nil)
	}
	if req.Worktree {
		top, err := worktree.Root(dir)
		if err != nil {
			return Meta{}, fmt.Errorf("worktree: %s is not in a git repository", dir)
		}
		w, err := worktree.Create(worktree.CreateOptions{Repo: top, Name: meta.ID, Dir: m.opts.WorktreeDir, Base: req.Base})
		if err != nil {
			return Meta{}, err
		}
		meta.Repo, meta.Worktree, meta.Branch, meta.Dir = top, w.Path, w.Branch, w.Path
		meta.RepoBranch = worktree.CurrentBranch(top)
		// Keep the same subdirectory inside the worktree.
		if rt, err := filepath.EvalSymlinks(top); err == nil {
			if rd, err := filepath.EvalSymlinks(dir); err == nil {
				if rel, err := filepath.Rel(rt, rd); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
					meta.Dir = filepath.Join(w.Path, rel)
				}
			}
		}
	}
	if !req.Worktree && req.Continues != "" {
		if prev, err := m.store.Load(req.Continues); err == nil && prev.Worktree != "" && within(dir, prev.Worktree) {
			meta.Repo, meta.Worktree, meta.Branch, meta.RepoBranch = prev.Repo, prev.Worktree, prev.Branch, prev.RepoBranch
		}
	}
	if main, err := worktree.MainRoot(meta.Dir); err == nil {
		meta.Checkout, meta.Remote = main, worktree.RemoteURL(main)
	}
	if err := m.store.Save(meta); err != nil {
		return Meta{}, err
	}
	s, err := newSession(m, a, meta)
	if err != nil {
		return Meta{}, err
	}
	s.envExtra = req.Env
	m.mu.Lock()
	m.live[meta.ID] = s
	m.mu.Unlock()
	s.publish(EventSession, meta)
	if req.Prompt != nil {
		if err := m.Prompt(ctx, meta.ID, *req.Prompt); err != nil {
			s.publish(EventError, map[string]string{"message": err.Error()})
		}
	}
	if req.LoadSession != "" {
		s.meta.ACPSession = req.LoadSession
	}
	m.goStart(s, req.LoadSession != "")
	return meta, nil
}

// Resume restarts the agent of a session that is not running, reloading
// its conversation when the agent supports session/load.
func (m *Manager) Resume(ctx context.Context, id string) (Meta, error) {
	if err := m.refusedClosed(id); err != nil {
		return Meta{}, err
	}
	if r := m.remote(id); r != nil {
		return r.Resume(ctx, id)
	}
	if t := m.term(id, TermAgent); t != nil && t.Running() {
		t.Kill() // leave terminal mode first: one program has the conversation at a time
	}
	if s := m.get(id); s != nil {
		s.mu.Lock()
		stopping := s.memberStop
		s.mu.Unlock()
		if stopping == nil {
			return s.Meta(), nil
		}
		select {
		case <-stopping:
		case <-ctx.Done():
			return Meta{}, ctx.Err()
		}
	}
	meta, err := m.store.Load(id)
	if err != nil {
		return Meta{}, fmt.Errorf("no session %s", id)
	}
	a, ok := m.reg.Get(meta.Agent)
	if !ok {
		return Meta{}, fmt.Errorf("unknown agent %q", meta.Agent)
	}
	if err := m.unwired(a, meta.Gateway && meta.Only == ""); err != nil {
		return Meta{}, err // unwired since it started
	}
	meta.Status, meta.Error, meta.Updated, meta.View, meta.StopReason = StatusStarting, "", time.Now().UTC(), "", ""
	meta.Outage = nil // resumed: it goes on
	s, err := newSession(m, a, meta)
	if err != nil {
		return Meta{}, err
	}
	m.mu.Lock()
	if m.live[id] != nil {
		m.mu.Unlock()
		return m.live[id].Meta(), nil
	}
	m.live[id] = s
	m.mu.Unlock()
	_ = m.store.Save(meta)
	s.publish(EventSession, meta)
	s.checkSignIn() // before anything is sent
	m.goStart(s, true)
	if w := meta.Allowance; w != nil {
		// It waited for allowance when it stopped (the Hub restarted): the
		// wait goes on, or ends now when its time has come.
		s.waitForAllowance(w)
	}
	return meta, nil
}

func (m *Manager) get(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.live[id]
}

func (m *Manager) forget(s *Session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.live[s.meta.ID] == s {
		delete(m.live, s.meta.ID)
	}
}

func (m *Manager) mustLive(id string) (*Session, error) {
	if s := m.get(id); s != nil {
		return s, nil
	}
	if _, err := m.store.Load(id); err != nil {
		return nil, fmt.Errorf("no session %s", id)
	}
	if m.agentTermRunning(id) {
		return nil, fmt.Errorf("session %s is in terminal mode; switch it back to conversation mode first", id)
	}
	return nil, fmt.Errorf("session %s is not running; resume it first", id)
}

// Sessions lists all sessions, newest first. Sessions recorded as live
// but not running in this process show as exited.
func (m *Manager) Sessions() ([]Meta, error) {
	all, err := m.store.Index()
	if err != nil {
		return nil, err
	}
	r := m.router()
	list := all[:0]
	for _, meta := range all {
		if r != nil && r.Owns(meta.ID) {
			continue // the router's copy is current
		}
		if s := m.get(meta.ID); s != nil {
			meta = s.Meta()
		} else if isLive(meta.Status) {
			meta.Status = StatusExited
			if meta.Outage == nil || meta.Outage.Running {
				meta.Outage = lostOutage(meta)
			}
		}
		list = append(list, m.withSignInNow(m.termStatus(meta)))
	}
	if r != nil {
		list = append(list, r.Sessions()...)
		sortMetas(list)
	}
	return list, nil
}

func isLive(status string) bool {
	switch status {
	case StatusStarting, StatusIdle, StatusRunning, StatusWaiting:
		return true
	}
	return false
}

// Session describes one session.
func (m *Manager) Session(id string) (Meta, error) {
	if r := m.remote(id); r != nil {
		return r.Session(id)
	}
	if s := m.get(id); s != nil {
		return m.withSignInNow(s.Meta()), nil
	}
	meta, err := m.store.Load(id)
	if err != nil {
		return meta, fmt.Errorf("no session %s", id)
	}
	if isLive(meta.Status) {
		meta.Status = StatusExited
		if meta.Outage == nil || meta.Outage.Running {
			meta.Outage = lostOutage(meta)
		}
	}
	return m.withSignInNow(m.termStatus(meta)), nil
}

// Prompt sends a user message: it runs now, or, while a turn runs, is
// delivered as req.Delivery says (queued by default). Pasted images are
// stored as attachments first.
func (m *Manager) Prompt(ctx context.Context, id string, req PromptRequest) error {
	_, err := m.PromptAck(ctx, id, req)
	return err
}

// PromptAck is Prompt, saying what became of the prompt: sent (nothing
// is ahead of it) or queued (it waits for the running turn, the prompts
// before it, or a hold). An error is a refusal: nothing was taken. A
// prompt with the ID of one already taken is not taken again (a client
// retrying a send whose answer it did not get): its ack says duplicate.
func (m *Manager) PromptAck(ctx context.Context, id string, req PromptRequest) (PromptAck, error) {
	if req.ID != "" && !validID(req.ID) {
		return PromptAck{}, fmt.Errorf("bad prompt id %q", req.ID)
	}
	if err := m.refusedClosed(id); err != nil {
		return PromptAck{}, err
	}
	if r := m.remote(id); r != nil {
		if err := r.Prompt(ctx, id, req); err != nil {
			return PromptAck{}, err
		}
		return PromptAck{OK: true, ID: req.ID}, nil
	}
	s, err := m.mustLive(id)
	if err != nil {
		return PromptAck{}, err
	}
	if req.ID == "" {
		req.ID = newID() // the answer still names it
	} else if s.tookPrompt(req.ID) {
		return PromptAck{OK: true, ID: req.ID, State: PromptDuplicate}, nil
	}
	if err := m.prompt(ctx, s, req); err != nil {
		s.forgetPrompt(req.ID)
		return PromptAck{}, err
	}
	return PromptAck{OK: true, ID: req.ID, State: s.promptState(req.ID)}, nil
}

func (m *Manager) prompt(ctx context.Context, s *Session, req PromptRequest) error {
	id := s.Meta().ID
	var err error
	if g, ok := goalCommand(req.Text); ok && len(req.Images)+len(req.Files)+len(req.Uploads) == 0 {
		return m.Goal(ctx, id, g) // "/goal …" typed is the goal, whoever runs it
	}
	if hp := m.promptHook.Load(); hp != nil {
		req.Text = (*hp)(id, req.Text)
	}
	rec := PromptRecord{Text: req.Text, Files: req.Files}
	if req.ID != "" {
		rec.ID, rec.Queued = req.ID, time.Now().UTC() // the client's: its event and queue entry carry it
	}
	for _, u := range req.Uploads {
		rel, err := saveUpload(s.Meta().Dir, u)
		if err != nil {
			return fmt.Errorf("file %s: %w", u.Name, err)
		}
		rec.Files = append(rec.Files, rel)
	}
	if rec.Images, err = m.attachImages(req.Images); err != nil {
		return err
	}
	if strings.TrimSpace(rec.Text) == "" && len(rec.Images) == 0 && len(rec.Files) == 0 {
		return errors.New("empty prompt")
	}
	if req.IfIdle {
		return s.enqueueIfIdle(rec)
	}
	return s.deliver(rec, req.Delivery)
}

// attachImages stores a prompt's images (or finds them by hash) as its
// attachments.
func (m *Manager) attachImages(imgs []ImageInput) ([]Attachment, error) {
	var out []Attachment
	for _, img := range imgs {
		var a Attachment
		var err error
		if img.Hash != "" {
			a, _, err = m.att.Get(img.Hash)
		} else {
			var data []byte
			data, err = base64.StdEncoding.DecodeString(img.Data)
			if err == nil {
				a, err = m.att.Save(data, img.MimeType)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("image: %w", err)
		}
		if !strings.HasPrefix(a.Mime, "image/") {
			return nil, fmt.Errorf("attachment %s is %s, not an image", a.Hash, a.Mime)
		}
		a.Path = "" // not shown to clients
		out = append(out, a)
	}
	return out, nil
}

// Cancel stops the session's current turn and drops queued prompts: for
// one who gives the turn up with all that was to follow (a workflow, the
// CLI). StopTurn keeps them.
func (m *Manager) Cancel(ctx context.Context, id string) error {
	if r := m.remote(id); r != nil {
		return r.Cancel(ctx, id)
	}
	if m.dropKeptWait(id) {
		return nil
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	return s.cancel(cancelDrop)
}

// StopTurn stops the session's current turn and keeps the queued prompts,
// paused: they run after ResumeQueue or behind the next prompt sent (the
// user's Stop).
func (m *Manager) StopTurn(ctx context.Context, id string) error {
	if r := m.remote(id); r != nil {
		return r.SessionDo(ctx, id, "POST", "cancel", CancelRequest{KeepQueue: true})
	}
	if m.dropKeptWait(id) {
		return nil
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	return s.cancel(cancelPause)
}

// CancelRequest is POST /v1/sessions/{id}/cancel's body; an empty one is
// Cancel, KeepQueue is StopTurn.
type CancelRequest struct {
	KeepQueue bool `json:"keep_queue,omitempty"`
}

// SendQueued sends a waiting prompt now: DeliverSteer hands it to the
// running turn, DeliverInterrupt stops that turn and runs it next, and an
// empty delivery steers when the agent can and interrupts otherwise.
func (m *Manager) SendQueued(ctx context.Context, id, qid, delivery string) error {
	if r := m.remote(id); r != nil {
		return r.SessionDo(ctx, id, "POST", "queue/"+qid+"/send", QueueSendRequest{Delivery: delivery})
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	return s.sendQueued(qid, delivery)
}

// QueueSendRequest is POST /v1/sessions/{id}/queue/{qid}/send's body.
type QueueSendRequest struct {
	Delivery string `json:"delivery,omitempty"`
}

// MoveQueued moves a waiting prompt to position to of the queue (0 runs
// next).
func (m *Manager) MoveQueued(ctx context.Context, id, qid string, to int) error {
	if r := m.remote(id); r != nil {
		return r.SessionDo(ctx, id, "POST", "queue/"+qid+"/move", QueueMoveRequest{To: to})
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	return s.moveQueued(qid, to)
}

// QueueMoveRequest is POST /v1/sessions/{id}/queue/{qid}/move's body.
type QueueMoveRequest struct {
	To int `json:"to"`
}

// ResumeQueue lets a queue that a StopTurn paused go on.
func (m *Manager) ResumeQueue(ctx context.Context, id string) error {
	if r := m.remote(id); r != nil {
		return r.SessionDo(ctx, id, "POST", "queue/resume", struct{}{})
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	s.resumeQueue()
	return nil
}

// Unqueue takes one waiting prompt back; the running turn goes on.
func (m *Manager) Unqueue(ctx context.Context, id, qid string) error {
	if r := m.remote(id); r != nil {
		return r.Unqueue(ctx, id, qid)
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	return s.unqueue(qid)
}

// Stop ends the session's agent process. The log stays; Resume restarts it.
func (m *Manager) Stop(ctx context.Context, id string) error {
	if r := m.remote(id); r != nil {
		return r.Stop(ctx, id)
	}
	if m.dropKeptWait(id) {
		return nil
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	s.endAllowanceWait("cancelled") // stopped by the person: the wait ends too
	s.stop()
	return nil
}

// goStart starts a session's agent in the background.
func (m *Manager) goStart(s *Session, resume bool) {
	m.starting.Add(1)
	go func() {
		defer m.starting.Done()
		s.start(resume)
	}()
}

// Close stops every live session (marking them stopped) and kills the
// terminals.
func (m *Manager) Close() {
	m.closeTerms()
	m.mu.Lock()
	for _, t := range m.waitTimers {
		t.Stop()
	}
	m.waitTimers = nil
	m.mu.Unlock()
	m.mu.Lock()
	var all []*Session
	for _, s := range m.live {
		all = append(all, s)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range all {
		wg.Add(1)
		go func() { defer wg.Done(); s.stop() }()
	}
	wg.Wait()
	// A session stopped while starting returns as soon as its agent is
	// gone; wait so nothing is written after Close.
	m.starting.Wait()
	m.saveMu.Lock()
	m.closed = true
	m.saveMu.Unlock()
}

// Events streams a session's events after since: first those logged,
// then new ones as they happen. The channel closes when ctx ends, the
// session stops, or the reader falls too far behind (reconnect with the
// last seq seen).
func (m *Manager) Events(ctx context.Context, id string, since int64) (<-chan Event, error) {
	if r := m.remote(id); r != nil {
		return r.Events(ctx, id, since)
	}
	s := m.get(id)
	if s == nil {
		if _, err := m.store.Load(id); err != nil {
			return nil, fmt.Errorf("no session %s", id)
		}
		past, err := m.store.ReadEvents(id, since)
		if err != nil {
			return nil, err
		}
		out := make(chan Event)
		go func() {
			defer close(out)
			for _, e := range past {
				select {
				case out <- e:
				case <-ctx.Done():
					return
				}
			}
		}()
		return out, nil
	}
	past, live, err := s.subscribe(since)
	if err != nil {
		return nil, err
	}
	out := make(chan Event)
	go func() {
		defer close(out)
		defer s.unsubscribe(live)
		for _, e := range past {
			select {
			case out <- e:
			case <-ctx.Done():
				return
			}
		}
		for {
			select {
			case e, ok := <-live:
				if !ok {
					return
				}
				select {
				case out <- e:
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

// ---- checkpoints ----

func (m *Manager) repoDir(id string) (string, error) {
	meta, err := m.Session(id)
	if err != nil {
		return "", err
	}
	if !worktree.IsRepo(meta.Dir) {
		return "", fmt.Errorf("%s is not a git repository; no checkpoints", meta.Dir)
	}
	return meta.Dir, nil
}

// Checkpoints lists a session's checkpoints (one before each turn that
// changed something).
func (m *Manager) Checkpoints(id string) ([]worktree.Checkpoint, error) {
	if r := m.remote(id); r != nil {
		return r.Checkpoints(id)
	}
	dir, err := m.repoDir(id)
	if err != nil {
		return nil, err
	}
	return worktree.Checkpoints(dir, id)
}

// Diff is the patch from checkpoint n to the working tree now.
func (m *Manager) Diff(id string, n int) (string, error) {
	if r := m.remote(id); r != nil {
		return r.Diff(id, n)
	}
	dir, err := m.repoDir(id)
	if err != nil {
		return "", err
	}
	return worktree.Diff(dir, id, n)
}

// Restore puts the working tree back to checkpoint n. Not while a turn
// is running.
func (m *Manager) Restore(id string, n int) (worktree.Checkpoint, error) {
	if r := m.remote(id); r != nil {
		return r.Restore(id, n)
	}
	dir, err := m.repoDir(id)
	if err != nil {
		return worktree.Checkpoint{}, err
	}
	s := m.get(id)
	if s != nil {
		if st := s.Meta().Status; st == StatusRunning || st == StatusWaiting {
			return worktree.Checkpoint{}, errors.New("a turn is running; cancel it first")
		}
	}
	backup, err := worktree.Restore(dir, id, n)
	if err != nil {
		return backup, err
	}
	if s != nil {
		s.publish(EventCheckpoint, map[string]any{"restored": n, "backup": backup})
	}
	return backup, nil
}

// SaveAttachment stores an uploaded file.
func (m *Manager) SaveAttachment(data []byte, mimeType string) (Attachment, error) {
	a, err := m.att.Save(data, mimeType)
	a.Path = ""
	return a, err
}

// Attachment returns a stored file.
func (m *Manager) Attachment(hash string) (Attachment, []byte, error) {
	return m.att.Get(hash)
}

// OpenAttachment opens a stored attachment's file (the caller closes it).
func (m *Manager) OpenAttachment(hash string) (Attachment, *os.File, error) {
	return m.att.Open(hash)
}

// mcpServers are the MCP servers given to a session: the extension's
// (the team bus, the `paddock` MCP server).
func (m *Manager) mcpServers(meta Meta) []acp.McpServer {
	if a, ok := m.reg.Get(meta.Agent); ok && a.NoMCP {
		return nil // it refuses session/new with any (Codewhale)
	}
	var out []acp.McpServer
	if x := m.extension(); x != nil {
		out = x.MCPServers(meta)
	}
	return append(out, requestMCP(meta.MCP)...)
}

// Publish adds an event to a running session's log and stream (used by
// extensions, e.g. kind "bus" for team messages). It reports whether the
// session is running.
func (m *Manager) Publish(id, kind string, data any) bool {
	if r := m.remote(id); r != nil {
		return r.Publish(id, kind, data)
	}
	s := m.get(id)
	if s == nil {
		return false
	}
	s.publish(kind, data)
	return true
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// self is the executable of the built-in drivers.
func (m *Manager) self() string {
	if m.opts.Self != "" {
		return m.opts.Self
	}
	exe, _ := os.Executable()
	return exe
}

// saveUpload writes an uploaded file under .paddock/attachments in dir,
// with its own name (numbered when taken), and returns its path relative
// to dir.
func saveUpload(dir string, u FileUpload) (string, error) {
	data, err := base64.StdEncoding.DecodeString(u.Data)
	if err != nil {
		return "", err
	}
	if len(data) > maxUpload {
		return "", fmt.Errorf("larger than %d MB", maxUpload>>20)
	}
	name := filepath.Base(filepath.Clean("/" + u.Name))
	if name == "/" || name == "." || strings.HasPrefix(name, ".") {
		name = "file" + name
	}
	att := filepath.Join(worktree.DirName, "attachments")
	if err := os.MkdirAll(filepath.Join(dir, att), 0o755); err != nil {
		return "", err
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		rel := filepath.Join(att, name)
		f, err := os.OpenFile(filepath.Join(dir, rel), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if os.IsExist(err) {
			name = fmt.Sprintf("%s-%d%s", base, i+1, ext)
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return rel, err
	}
}

// SetPromptHook sets a function that may rewrite the text of a prompt to a
// local session just before it is delivered.
func (m *Manager) SetPromptHook(f func(id, text string) string) { m.promptHook.Store(&f) }
