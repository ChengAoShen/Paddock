package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/shellenv"
)

// ImageInput is an image sent with a prompt: base64 Data with its MimeType
// (pasted now), or the Hash of an attachment uploaded before.
type ImageInput struct {
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Hash     string `json:"hash,omitempty"`
}

// PromptRequest is one user message.
type PromptRequest struct {
	Text   string       `json:"text"`
	Images []ImageInput `json:"images,omitempty"`
	// Files are paths (relative to the session directory) to attach.
	Files []string `json:"files,omitempty"`
	// Uploads are files from elsewhere (picked or dropped in the app):
	// saved under .paddock/attachments in the session directory, then
	// attached as Files.
	Uploads []FileUpload `json:"uploads,omitempty"`
	// Delivery is how the prompt reaches an agent that is working: one of
	// the Deliver constants; empty is DeliverQueue.
	Delivery string `json:"delivery,omitempty"`
	// ID is the client's id for the prompt (optional): the prompt's queue
	// entry and event carry it, the answer names it (PromptAck), and a
	// prompt sent again with it is not taken twice.
	ID string `json:"id,omitempty"`
	// IfIdle: Paddock's own note for an agent with nothing to do (the
	// team's messages). It is taken only when no turn runs and nothing
	// waits or is held; otherwise it is refused (ErrNotIdle) and nothing
	// is taken, so it never sits in, jumps ahead of or unpauses the
	// person's queue. A busy agent gets such messages with its next
	// prompt (Extension.PromptPrefix) instead.
	IfIdle bool `json:"if_idle,omitempty"`
}

// Deliveries: how a prompt sent while a turn runs reaches the agent. An
// idle agent runs the prompt at once whichever is asked.
const (
	// DeliverQueue runs it after the running turn and the prompts already
	// waiting.
	DeliverQueue = "queue"
	// DeliverSteer hands it to the running turn, which reads it at its
	// next step (agents that can: Meta.Steer). Without a turn to steer, or
	// with an agent that cannot, it runs next.
	DeliverSteer = "steer"
	// DeliverInterrupt stops the running turn and runs it next; the other
	// waiting prompts stay, after it.
	DeliverInterrupt = "interrupt"
)

// FileUpload is a file sent with a prompt: its Name and base64 Data.
type FileUpload struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

// maxUpload is the largest file a prompt may carry.
const maxUpload = 32 << 20

// authTimeout bounds an agent's ACP authenticate: one that does it by
// itself is quick, one signed out may wait forever.
var authTimeout = 30 * time.Second

// PromptRecord is how a prompt is logged: images by attachment hash.
type PromptRecord struct {
	// ID and Queued are set while the prompt waits for its turn (see
	// QueuedPrompt); the prompt event keeps them.
	ID     string    `json:"id,omitempty"`
	Queued time.Time `json:"queued,omitempty"`
	Text   string    `json:"text"`
	// Context is text Paddock sent before the prompt (an extension's
	// PromptPrefix: unread team messages, a rewind note).
	Context string       `json:"context,omitempty"`
	Images  []Attachment `json:"images,omitempty"`
	Files   []string     `json:"files,omitempty"`
	// Steered: the prompt was handed to the turn that was running
	// (DeliverSteer); no turn of its own follows it.
	Steered bool `json:"steered,omitempty"`
	// Origin is set when Paddock sent the prompt itself: "approval" for a
	// deny reason delivered on its own.
	Origin string `json:"origin,omitempty"`
	// Retry: the prompt was sent before and Claude Code refused it unsent
	// (the conversation began on another sign-in); its event is in the
	// log already.
	Retry bool `json:"retry,omitempty"`
}

// QueuedPrompt is a prompt that waits for the running turn to end.
type QueuedPrompt struct {
	ID     string    `json:"id"`
	Text   string    `json:"text,omitempty"`
	Images int       `json:"images,omitempty"`
	Files  int       `json:"files,omitempty"`
	Time   time.Time `json:"time"`
}

// Session is a live agent session. It runs on its own, independent of
// any client: clients subscribe to its events and send it prompts.
type Session struct {
	m        *Manager
	agent    Agent
	envExtra map[string]string // from the create request; not persisted (may hold secrets)
	started  time.Time         // when the agent's program was started

	mu      sync.Mutex
	saveMu  sync.Mutex
	meta    Meta
	client  *acp.Client
	log     *eventLog
	seq     int64
	subs    map[chan Event]struct{}
	queue   []PromptRecord
	took    []string // the clients' ids of the last prompts taken (promptack.go)
	paused  bool     // the queue waits for the user: a Stop left prompts in it
	running bool     // a turn is running
	// turnCtx is the running turn's (its prompt's) context, turnStop ends
	// it: a stop then reaches the turn even before its prompt is sent.
	turnCtx  context.Context
	turnStop context.CancelFunc
	steer    bool // the agent takes a message for its running turn
	ready    bool
	stopped  bool
	pending  int // permission requests waiting

	// signInHold: the queue waits for the user whatever is sent, as the
	// Claude Code session is under another sign-in than it began on
	// (signin.go); adopt: when the user lets it go on, the next turn that
	// goes through makes the current sign-in the session's.
	signInHold, adopt bool
	// allow: the session waits for allowance (allowance.go) until the
	// timer sends the agent on.
	allow      *AllowanceWait
	allowTimer *time.Timer
	allowGen   int // which wait the timer belongs to
	// Paddock's own auto-compaction (autocompact.go): the context use the
	// agent last reported, the command it lists to compact, a turn that
	// ended and was not yet looked at, a compaction running, and the use
	// at which one freed nothing.
	ctxUsed, ctxSize int64
	compactCmd       string
	compactCheck     bool
	compacting       bool
	compactStuck     int64

	notes      []string                // deny reasons for the next turn
	wantMode   string                  // the agent mode Paddock last set (its echo is not the agent's own switch)
	grantTimer *time.Timer             // ends a mode grant
	calls      map[string]acp.ToolCall // recent tool calls by id (permission requests refer to them)
	// writes is what the person allowed of the file writes of a program
	// that writes without asking (askwrite.go).
	writes writeGrants
	tasks  []BackgroundTask // the agent's background tasks (tasks.go)

	// The goal (goal.go): whether the agent lists a goal command (and
	// has listed its commands at all), whether it reports its goal's
	// state, the quiet count of a program's goal, the running turn's
	// origin, and the goal's reply since its last prompt (with the id of
	// the message its text last came in, and whether a tool call came
	// since).
	goalCmd, cmdsSeen, goalReports bool
	goalTimer                      *time.Timer
	turnOrigin                     string
	turnText                       strings.Builder
	turnMsg                        string
	turnBreak                      bool
	// goalImages go with the prompt that starts the goal set last.
	goalImages []Attachment

	wake       chan struct{}
	quit       chan struct{}
	memberStop chan struct{} // non-nil while a reclaim stop is in progress
	loading    atomic.Bool   // session/load is replaying history
}

func newSession(m *Manager, a Agent, meta Meta) (*Session, error) {
	f, last, err := m.store.openLog(meta.ID)
	if err != nil {
		return nil, err
	}
	m.dropGrant(&meta) // grants do not survive a restart
	goalRestarted(&meta)
	meta.markStatus(meta.Status, meta.Updated) // started or resumed (history.go)
	return &Session{m: m, agent: a, meta: meta, log: f, seq: last, subs: map[chan Event]struct{}{},
		wake: make(chan struct{}, 1), quit: make(chan struct{}), calls: map[string]acp.ToolCall{}}, nil
}

// Meta is a copy of the session's description.
func (s *Session) Meta() Meta {
	s.mu.Lock()
	defer s.mu.Unlock()
	meta := s.meta
	meta.Queue = s.queuedLocked()
	meta.QueuePaused = (s.paused || s.signInHold) && len(s.queue) > 0
	meta.Steer = s.steer
	meta.Background = s.tasksRunningCountLocked()
	meta.AutoCompact = s.autoCompactLocked()
	if s.allow != nil {
		w := *s.allow
		meta.Allowance = &w
	}
	return meta
}

// queuedLocked lists the waiting prompts; the caller holds s.mu.
func (s *Session) queuedLocked() []QueuedPrompt {
	var out []QueuedPrompt
	for _, p := range s.queue {
		out = append(out, QueuedPrompt{ID: p.ID, Text: p.Text, Images: len(p.Images), Files: len(p.Files), Time: p.Queued})
	}
	return out
}

// publishQueueLocked tells clients the queue as it now is (all of it:
// an event after a restart or a cancel replaces what came before), and
// whether it is paused.
func (s *Session) publishQueueLocked() {
	if len(s.queue) == 0 {
		s.paused = false // nothing to hold back
	}
	raw, _ := json.Marshal(struct {
		Queue  []QueuedPrompt `json:"queue"`
		Paused bool           `json:"paused,omitempty"`
	}{s.queuedLocked(), s.paused || s.signInHold})
	s.publishLocked(EventQueue, raw)
}

// publish appends an event to the log and hands it to subscribers. A
// subscriber that cannot keep up is dropped; it can reconnect with since.
func (s *Session) publish(kind string, data any) {
	var raw json.RawMessage
	if data != nil {
		raw, _ = json.Marshal(data)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publishLocked(kind, raw)
}

func (s *Session) publishLocked(kind string, raw json.RawMessage) {
	s.seq++
	e := Event{Seq: s.seq, Time: time.Now().UTC(), Session: s.meta.ID, Kind: kind, Data: raw}
	if b, err := json.Marshal(e); err == nil && s.log != nil {
		if err := s.log.write(kind, append(b, '\n')); err != nil {
			s.m.log.Warn("session log write failed", "session", s.meta.ID, "err", err)
		}
	}
	if x := s.m.extension(); x != nil {
		x.Event(e)
	}
	s.m.feedEvent(e)
	for ch := range s.subs {
		select {
		case ch <- e:
		default:
			delete(s.subs, ch)
			close(ch)
		}
	}
}

// subscribe returns past events after since and a channel of new ones,
// with nothing lost or repeated in between.
func (s *Session) subscribe(since int64) ([]Event, chan Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	past, err := s.m.store.ReadEvents(s.meta.ID, since)
	if err != nil {
		return nil, nil, err
	}
	ch := make(chan Event, 1024)
	if s.stopped {
		close(ch)
	} else {
		s.subs[ch] = struct{}{}
	}
	return past, ch, nil
}

func (s *Session) unsubscribe(ch chan Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.subs[ch]; ok {
		delete(s.subs, ch)
		close(ch)
	}
}

// setStatus records a status change. A session that has stopped, exited
// or failed keeps that status (a resume makes a new Session).
func (s *Session) setStatus(status, errMsg string) {
	s.mu.Lock()
	if (s.meta.Status == status && errMsg == "") || final(s.meta.Status) {
		s.mu.Unlock()
		return
	}
	s.meta.Status, s.meta.Updated = status, time.Now().UTC()
	s.meta.markStatus(status, s.meta.Updated)
	if errMsg != "" {
		s.meta.Error = errMsg
	}
	ev := map[string]string{"status": status, "error": errMsg}
	if status == StatusStopped && s.meta.StopReason != "" {
		ev["reason"] = s.meta.StopReason // idle.go
	}
	raw, _ := json.Marshal(ev)
	s.publishLocked(EventStatus, raw)
	s.mu.Unlock()
	s.save()
}

func final(status string) bool {
	return status == StatusStopped || status == StatusExited || status == StatusError
}

// save writes the session's current meta. Saves are serialized and each
// takes the latest meta, so an older snapshot never lands last.
func (s *Session) save() {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.m.saveMu.RLock()
	defer s.m.saveMu.RUnlock()
	if s.m.closed {
		return // agentd stopped; the session's last state was saved then
	}
	s.mu.Lock()
	s.meta.Updated = time.Now().UTC()
	meta := s.meta
	s.mu.Unlock()
	if err := s.m.store.Save(meta); err != nil {
		s.m.log.Warn("session save failed", "session", meta.ID, "err", err)
	}
}

func (s *Session) fail(err error) {
	s.mu.Lock()
	ready := s.ready
	s.mu.Unlock()
	if s.agent.SignIn != "" && !ready {
		// Droid, Qoder: the program's own sign-in, not Paddock's wiring, is
		// what a failed start usually lacks.
		err = fmt.Errorf("%w (%s needs %s, even when wired to the pool)", err, s.agent.Name, s.agent.SignIn)
	}
	s.publish(EventError, map[string]string{"message": err.Error()})
	s.setStatus(StatusError, err.Error())
	s.shutdown()
}

// start launches the agent and opens (or, when resuming, loads) the ACP
// session, then processes queued prompts.
func (s *Session) start(resume bool) {
	meta := s.Meta()
	logf, err := openAgentLog(filepath.Join(s.m.store.Dir(meta.ID), "agent.log")) // agentlog.go: capped
	if err != nil {
		s.fail(err)
		return
	}
	gateway := gatewayFor(s.m.opts.Gateway, meta)
	ag := s.agent
	if meta.Driver == "native" {
		ag = NativeAgent(ag, s.m.self())
	}
	launch := s.launch(meta)
	env := ag.envMap(meta.ID, gateway, nil)
	s.m.holdRoute(&launch, meta.Agent, meta.Driver, gateway, env)
	poolList := s.m.poolFacts(&launch, meta, gateway, env)
	for k, obj := range launch.JSONEnv {
		if v, err := agentcfg.MergeJSON(env[k], obj); err == nil {
			env[k] = v
		}
	}
	for _, extra := range []map[string]string{launch.Env, s.envExtra} {
		for k, v := range extra {
			setEnv(env, k, v)
		}
	}
	codexUnsigned(meta, gateway, env)
	s.m.claudeUnsigned(ag, gateway, env)
	env["PADDOCK_SESSION"] = meta.ID
	// A Claude Code adapter refuses to start inside another Claude Code
	// session, and a Claude Code that sees a session's marks runs as its
	// child, on its model: agentd sessions are top-level. A session that
	// names its model runs that one, not the environment's.
	unset := shellenv.ParentSessionNames(os.Environ())
	if meta.Model != "" {
		unset = append(unset, "ANTHROPIC_MODEL")
	}
	unset = append(unset, inheritedUnset(s.m.opts.Gateway, gateway, meta.Agent, env)...)
	unset = append(unset, proxyEnv(env, gateway)...)
	client, err := acp.Start(acp.Options{
		Command: ag.Command, Args: append(append([]string(nil), ag.Args...), launch.Args...),
		Env:      envList(env),
		Unset:    unset,
		Dir:      meta.Dir,
		Handler:  s,
		Stderr:   logf,
		Log:      s.m.log,
		ReadOnly: meta.SideOf != "" || meta.Role == RoleAdvisor, // a side thread or an advisor writes nothing, asked or not
	})
	if err != nil {
		logf.Close()
		s.fail(startFailure(s.agent.Name, s.agent.Command, s.agent.Install, err, 0, false, ""))
		return
	}
	go func() { <-client.Done(); logf.Close() }()
	s.mu.Lock()
	s.client, s.started = client, time.Now()
	stopped := s.stopped
	s.mu.Unlock()
	if stopped {
		_ = client.Close()
		return
	}
	go s.watch(client)

	// npx may download the adapter on first use, hence the long timeout.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	info, err := client.Initialize(ctx)
	if err != nil {
		// A program that is missing or refuses to start ends at once: say
		// so plainly rather than the failed handshake.
		select {
		case <-client.Done():
		case <-time.After(2 * time.Second):
		}
		if client.Exited() {
			s.fail(s.exitedAtStart(client))
		} else {
			s.fail(fmt.Errorf("initialize: %w", err))
		}
		return
	}
	if resume && meta.ACPSession != "" && client.CanLoad() {
		s.loading.Store(true)
		load := acp.LoadSessionRequest{SessionID: meta.ACPSession, Cwd: meta.Dir, McpServers: s.m.mcpServers(meta)}
		load.AdditionalDirectories, _, load.Meta = sessionExtras(client, launch)
		_, err = client.LoadSession(ctx, load)
		s.loading.Store(false)
		if err != nil {
			s.publish(EventNotice, map[string]string{"message": "could not reload the agent's session, starting a new one: " + err.Error()})
		}
	} else if resume {
		err = errors.New("agent cannot reload sessions")
		s.publish(EventNotice, map[string]string{"message": "the agent cannot reload its earlier session; continuing in a new one without its history"})
	}
	if !resume || err != nil {
		res, err := s.newACPSession(ctx, client, info, meta.Dir, launch)
		if err != nil {
			s.fail(err)
			return
		}
		s.mu.Lock()
		s.meta.ACPSession = res.SessionID
		s.mu.Unlock()
	}
	sid := s.Meta().ACPSession
	s.startMode(ctx, client, sid)
	s.startModel(ctx, client, sid, meta.Model, launch)
	if meta.Effort != "" && !launch.OwnModel {
		if err := setEffort(ctx, client, sid, meta.Effort); err != nil && !launch.OwnEffort {
			s.publish(EventNotice, map[string]string{"message": "effort not set: " + err.Error()})
		}
	}
	s.startOptions(ctx, client, sid, launch)
	models, current := client.Models(sid)
	options := client.ConfigOptions(sid)
	if options == nil {
		options = []acp.ConfigOption{}
	}
	rep := Reported{Models: models, ConfigOptions: options}
	if st := client.Modes(sid); st != nil {
		rep.Modes = st.AvailableModes
	}
	for c := range info.AgentCapabilities.SessionCapabilities {
		rep.Capabilities = append(rep.Capabilities, c)
	}
	sort.Strings(rep.Capabilities)
	if !poolList {
		s.m.noteReported(meta, rep)
	}
	s.publish(EventReady, map[string]any{
		"agent":           info.AgentInfo,
		"capabilities":    info.AgentCapabilities,
		"acp_session":     sid,
		"modes":           client.Modes(sid),
		"models":          models,
		"model":           current,
		"configOptions":   options,
		"permission_mode": s.Meta().PermissionMode,
		"mode":            s.Meta().Mode,
		"steer":           client.CanSteer(),
	})
	s.mu.Lock()
	s.steer = client.CanSteer()
	s.ready = true
	stopped = s.stopped
	s.mu.Unlock()
	if stopped {
		return // stopped while starting: stop recorded it
	}
	s.save()
	s.setStatus(StatusIdle, "")
	go s.loop()
	s.poke()
}

// newACPSession opens a session, signing in first if the agent asks.
func (s *Session) newACPSession(ctx context.Context, c *acp.Client, info *acp.InitializeResponse, dir string, l agentcfg.Launch) (*acp.NewSessionResponse, error) {
	req := acp.NewSessionRequest{Cwd: dir, McpServers: s.m.mcpServers(s.Meta())}
	var prompt string
	req.AdditionalDirectories, prompt, req.Meta = sessionExtras(c, l)
	if prompt != "" {
		req.SystemPrompt = &acp.SystemPrompt{Mode: "append", Content: []acp.ContentBlock{acp.TextBlock(prompt)}}
	}
	res, err := c.NewSession(ctx, req)
	if !acp.IsCode(err, acp.CodeAuthRequired) {
		return res, err
	}
	method := s.agent.AuthMethod
	var terminal []string
	for _, m := range info.AuthMethods {
		if method == "" && (m.Type == "" || m.Type == "agent") {
			method = m.ID
		}
		if m.Type == "terminal" {
			terminal = append(terminal, strings.TrimSpace(s.agent.Command+" "+strings.Join(m.Args, " ")))
		}
	}
	if method == "" {
		return nil, fmt.Errorf("%s needs you to sign in first: run %s", s.agent.Name, strings.Join(terminal, " or "))
	}
	// Bounded: an agent signed out may never answer (Qoder CLI 1.1 waits
	// for a login that only its own terminal can do).
	actx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()
	if err := c.Authenticate(actx, method); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%s did not finish signing in (%s): sign in with the program itself first", s.agent.Name, method)
		}
		return nil, fmt.Errorf("sign in with %s: %w", method, err)
	}
	return c.NewSession(ctx, req)
}

// watch notices the agent process ending on its own.
func (s *Session) watch(c *acp.Client) {
	<-c.Done()
	s.mu.Lock()
	stopped := s.stopped
	s.mu.Unlock()
	if stopped {
		return
	}
	msg := "agent exited"
	if err := c.ExitErr(); err != nil {
		msg = err.Error()
	}
	s.mu.Lock()
	ready := s.ready
	s.mu.Unlock()
	if !ready {
		msg = s.exitedAtStart(c).Error()
	}
	s.publish(EventError, map[string]string{"message": msg})
	s.setStatus(StatusExited, msg)
	s.shutdown()
}

// shutdown ends the session's goroutines and subscriptions and removes it
// from the live set. The agent process must already be gone or going.
func (s *Session) shutdown() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	close(s.quit)
	if s.grantTimer != nil {
		s.grantTimer.Stop()
		s.grantTimer = nil
	}
	if s.allowTimer != nil {
		s.allowTimer.Stop()
		s.allowTimer, s.allow = nil, nil
	}
	dropped := s.meta.ModeGrant != nil
	s.m.dropGrant(&s.meta)
	for ch := range s.subs {
		delete(s.subs, ch)
		close(ch)
	}
	if s.log != nil {
		s.log.Close()
		s.log = nil
	}
	c, started := s.client, s.started
	s.mu.Unlock()
	if dropped {
		s.save()
	}
	s.m.forget(s)
	hermes := s.agent.ID == "hermes" && !started.IsZero()
	if c != nil || hermes {
		go func() {
			if c != nil {
				_ = c.Close()
			}
			if hermes {
				s.m.stopHermesGateway(hermesHome(s.envExtra), started)
			}
		}()
	}
}

// stop kills the agent.
func (s *Session) stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	c := s.client
	s.mu.Unlock()
	if meta := s.Meta(); meta.Gateway {
		gatewayDrop(s.m.opts.Gateway, meta.ID)
	}
	s.setStatus(StatusStopped, "")
	s.shutdown()
	if c != nil {
		_ = c.Close()
	}
}

// exitedAtStart is the error for an agent process that ended before it was
// ready: not installed (exit 127, what a shell or npx says of a missing
// program) or refusing to start, with what it printed.
func (s *Session) exitedAtStart(c *acp.Client) error {
	tail := ""
	if b, err := os.ReadFile(filepath.Join(s.m.store.Dir(s.Meta().ID), "agent.log")); err == nil {
		tail = lastLines(string(b), 3)
	}
	return startFailure(s.agent.Name, s.agent.Command, s.agent.Install, nil, c.ExitCode(), true, tail)
}

// startFailure words a failed start. err is the failure to launch the
// process (the program is not found, or cannot be run); when the process
// ran and ended, exited is set with its exit code and the end of what it
// printed.
func startFailure(name, command, install string, err error, code int, exited bool, stderr string) error {
	hint := ""
	if install != "" {
		hint = " (install: " + install + ")"
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s is not installed: %s was not found%s", name, command, hint)
		}
		return fmt.Errorf("%s refused to start: %s", name, strings.TrimPrefix(err.Error(), "start "+command+": "))
	}
	if exited && code == 127 {
		return fmt.Errorf("%s is not installed: %s was not found%s", name, command, hint)
	}
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		if code >= 0 {
			msg = fmt.Sprintf("it exited with status %d and said nothing", code)
		} else {
			msg = "it was stopped before it answered"
		}
	}
	return fmt.Errorf("%s refused to start: %s", name, msg)
}

// lastLines is the last n non-empty lines of s, joined, at most 400 bytes.
func lastLines(s string, n int) string {
	var ls []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			ls = append(ls, l)
		}
	}
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	out := strings.Join(ls, " / ")
	if len(out) > 400 {
		out = "…" + out[len(out)-400:]
	}
	return out
}
