package agentd

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
	"paddock/internal/shellenv"
	"paddock/internal/worktree"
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
	log     *os.File
	seq     int64
	subs    map[chan Event]struct{}
	queue   []PromptRecord
	took    []string // the clients' ids of the last prompts taken (promptack.go)
	paused  bool     // the queue waits for the user: a Stop left prompts in it
	running bool     // a turn is running
	steer   bool     // the agent takes a message for its running turn
	ready   bool
	stopped bool
	pending int // permission requests waiting

	// signInHold: the queue waits for the user whatever is sent, as the
	// Claude Code session is under another sign-in than it began on
	// (signin.go); adopt: when the user lets it go on, the next turn that
	// goes through makes the current sign-in the session's.
	signInHold, adopt bool
	// allow: the session waits for allowance (allowance.go) until the
	// timer sends the agent on.
	allow      *AllowanceWait
	allowTimer *time.Timer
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
	tasks      []BackgroundTask        // the agent's background tasks (tasks.go)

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

	wake    chan struct{}
	quit    chan struct{}
	loading atomic.Bool // session/load is replaying history
}

func newSession(m *Manager, a Agent, meta Meta) (*Session, error) {
	f, last, err := m.store.openLog(meta.ID)
	if err != nil {
		return nil, err
	}
	m.dropGrant(&meta) // grants do not survive a restart
	goalRestarted(&meta)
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
		if _, err := s.log.Write(append(b, '\n')); err != nil {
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
	logf, err := os.OpenFile(filepath.Join(s.m.store.Dir(meta.ID), "agent.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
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
		s.fail(fmt.Errorf("%w (install: %s)", err, s.agent.Install))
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
		s.fail(fmt.Errorf("initialize: %w", err))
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

// enqueue adds a prompt; it runs once the agent is ready and earlier
// prompts are done. first puts it before those; a paused queue takes it
// first too and goes on (a message sent after a Stop is what the user
// wants now, and the prompts held back follow it).
func (s *Session) enqueue(p PromptRecord, first bool) error {
	if p.Origin != OriginAllowance {
		s.endAllowanceWait("cleared") // what is sent now is tried now
	}
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return errors.New("session is not running; resume it first")
	}
	if p.ID == "" {
		p.ID, p.Queued = newID(), time.Now().UTC()
	}
	if first || s.paused && !s.signInHold { // held for the sign-in, the refused prompt stays first
		s.queue = append([]PromptRecord{p}, s.queue...)
	} else {
		s.queue = append(s.queue, p)
	}
	s.paused = false
	s.publishQueueLocked()
	s.mu.Unlock()
	s.poke()
	return nil
}

// deliver takes a new prompt the way how says (a Deliver constant).
func (s *Session) deliver(p PromptRecord, how string) error {
	switch how {
	case "", DeliverQueue:
		return s.enqueue(p, false)
	case DeliverSteer:
		if ok, err := s.steerInto(p); ok || err != nil {
			return err
		}
		return s.enqueue(p, true)
	case DeliverInterrupt:
		s.mu.Lock()
		running := s.running
		s.mu.Unlock()
		if err := s.enqueue(p, true); err != nil {
			return err
		}
		if running {
			return s.cancel(cancelKeep)
		}
		return nil
	}
	return fmt.Errorf("unknown delivery %q (queue, steer, interrupt)", how)
}

// steerInto hands p to the running turn, if there is one and the agent
// steers. The prompt then belongs to that turn: its event is marked
// steered and no turn starts for it. false: nothing was sent.
func (s *Session) steerInto(p PromptRecord) (bool, error) {
	s.mu.Lock()
	ok := s.steer && s.running && !s.compacting && !s.stopped
	c, sid := s.client, s.meta.ACPSession
	s.mu.Unlock()
	if !ok {
		return false, nil
	}
	blocks, err := s.blocks(p, c.Info())
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	outcome, err := c.Steer(ctx, sid, blocks)
	if err != nil {
		s.m.log.Warn("steer failed; the prompt runs next instead", "session", s.meta.ID, "err", err)
		return false, nil
	}
	if outcome != acp.SteerInjected && outcome != acp.SteerStartedNewTurn {
		return false, nil // the turn ended first
	}
	if p.ID == "" {
		p.ID, p.Queued = newID(), time.Now().UTC()
	}
	p.Steered = true
	s.publish(EventPrompt, p)
	return true, nil
}

// sendQueued sends a waiting prompt now: steered into the running turn,
// or (interrupt) next, stopping that turn. An empty how steers when the
// agent can and interrupts otherwise.
func (s *Session) sendQueued(qid, how string) error {
	s.mu.Lock()
	i := s.queuedIndexLocked(qid)
	if i < 0 {
		s.mu.Unlock()
		return fmt.Errorf("no queued prompt %s", qid)
	}
	if how == "" {
		how = DeliverInterrupt
		if s.steer && s.running {
			how = DeliverSteer
		}
	}
	if how != DeliverSteer && how != DeliverInterrupt {
		s.mu.Unlock()
		return fmt.Errorf("unknown delivery %q (steer, interrupt)", how)
	}
	p, running := s.queue[i], s.running
	s.queue = append(s.queue[:i:i], s.queue[i+1:]...)
	if how == DeliverInterrupt {
		s.queue = append([]PromptRecord{p}, s.queue...)
		s.paused = false
		s.publishQueueLocked()
		s.mu.Unlock()
		s.poke()
		if running {
			return s.cancel(cancelKeep)
		}
		return nil
	}
	s.publishQueueLocked()
	s.mu.Unlock()
	ok, err := s.steerInto(p)
	if ok {
		return nil
	}
	// Not sent: it waits where a prompt sent now belongs, at the front.
	if e := s.enqueue(p, true); e != nil {
		return e
	}
	return err
}

// queuedIndexLocked is where the waiting prompt qid is, or -1.
func (s *Session) queuedIndexLocked(qid string) int {
	for i, p := range s.queue {
		if p.ID == qid {
			return i
		}
	}
	return -1
}

// moveQueued moves a waiting prompt to position to (0 runs next; past
// the end is the end).
func (s *Session) moveQueued(qid string, to int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.queuedIndexLocked(qid)
	if i < 0 {
		return fmt.Errorf("no queued prompt %s", qid)
	}
	to = max(0, min(to, len(s.queue)-1))
	if to == i {
		return nil
	}
	p := s.queue[i]
	q := append(s.queue[:i:i], s.queue[i+1:]...)
	s.queue = append(q[:to:to], append([]PromptRecord{p}, q[to:]...)...)
	s.publishQueueLocked()
	return nil
}

// resumeQueue lets a paused queue go on.
func (s *Session) resumeQueue() {
	s.mu.Lock()
	if s.paused || s.signInHold {
		s.adopt = s.adopt || s.signInHold
		s.paused, s.signInHold = false, false
		s.publishQueueLocked()
	}
	s.mu.Unlock()
	s.poke()
}

// unqueue takes a waiting prompt back. A prompt whose turn has started is
// no longer in the queue and is left alone.
func (s *Session) unqueue(qid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.queuedIndexLocked(qid); i >= 0 {
		s.queue = append(s.queue[:i:i], s.queue[i+1:]...)
		s.publishQueueLocked()
		return nil
	}
	return fmt.Errorf("no queued prompt %s", qid)
}

func (s *Session) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Session) next() (PromptRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ready || s.stopped || s.paused || s.signInHold || s.allow != nil || len(s.queue) == 0 {
		return PromptRecord{}, false
	}
	p := s.queue[0]
	s.queue = s.queue[1:]
	s.running = true // from here, so that nothing sent meanwhile takes the turn for over
	s.publishQueueLocked()
	return p, true
}

func (s *Session) loop() {
	for {
		select {
		case <-s.wake:
		case <-s.quit:
			return
		}
		for {
			s.autoCompact() // between turns, before the next prompt
			p, ok := s.next()
			if !ok {
				break
			}
			s.turn(p)
		}
	}
}

// turn runs one prompt: checkpoint the tree, send the prompt, wait for
// the agent to end the turn.
func (s *Session) turn(p PromptRecord) {
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()
	s.mu.Lock()
	s.meta.Turns++
	n := s.meta.Turns
	meta := s.meta
	c := s.client
	if s.meta.Title == "" {
		s.meta.Title = PromptTitle(p.Text)
	}
	s.mu.Unlock()
	// A side thread or an advisor only reads: its turns change nothing to
	// go back to (an advisor works in its lead's folder: those are the lead's).
	if meta.SideOf == "" && meta.Role != RoleAdvisor && worktree.IsRepo(meta.Dir) {
		cp, created, err := worktree.Snapshot(meta.Dir, meta.ID, fmt.Sprintf("before turn %d: %s", n, firstLine(p.Text, 60)))
		if err != nil {
			s.publish(EventNotice, map[string]string{"message": "checkpoint failed: " + err.Error()})
		} else if created {
			s.publish(EventCheckpoint, cp)
		}
	}
	blocks, err := s.blocks(p, c.Info())
	if err != nil {
		s.publish(EventError, map[string]string{"message": err.Error()})
		return
	}
	if x := s.m.extension(); x != nil {
		if pre := x.PromptPrefix(meta.ID); pre != "" {
			p.Context = pre
		}
	}
	if notes := s.takeNotes(); notes != "" {
		if p.Context != "" {
			p.Context += "\n\n"
		}
		p.Context += notes
	}
	if p.Context != "" {
		blocks = append([]acp.ContentBlock{acp.TextBlock(p.Context)}, blocks...)
	}
	s.goalTurnStarted(p)
	s.publish(EventPrompt, p)
	s.setStatus(StatusRunning, "")
	started := time.Now()
	res, err := c.Prompt(context.Background(), meta.ACPSession, blocks)
	end := map[string]any{}
	// Out of allowance: the gateway ended the turn (whatever the agent
	// made of it) and the session waits until the allowance is back.
	var wait *AllowanceWait
	if cancelled := err == nil && res.StopReason == acp.StopCancelled; !cancelled {
		wait = s.allowanceAfter(started)
	}
	if wait != nil {
		end["error_kind"] = ErrorKindAllowance
		end["allowance"] = wait
		if err == nil {
			end["error"] = wait.Message
		}
	}
	if err != nil {
		end["error"] = err.Error()
		if refusal(err) {
			end["error_kind"] = acp.ErrorKindAccount
			s.refused(p, err)
		}
	} else {
		s.mu.Lock()
		if s.adopt { // the user let it go on, and it did: on the sign-in it has now
			s.adopt = false
			s.m.adoptSignIn(&s.meta)
		}
		s.mu.Unlock()
		end["stop_reason"] = res.StopReason
		if res.Usage != nil {
			end["usage"] = res.Usage // the turn's tokens, from agents that tell them
		}
	}
	s.mu.Lock()
	s.running = false // what is sent from now on is for the next turn
	s.mu.Unlock()
	// Idle before the turn's end is told: one who acts on turn_end (a
	// restore, the next prompt) finds the session no longer running.
	s.mu.Lock()
	stopped := s.stopped
	s.mu.Unlock()
	if wait != nil && !stopped {
		s.waitForAllowance(wait) // before idle: nothing queued starts meanwhile
	}
	if !stopped {
		s.setStatus(StatusIdle, "")
	}
	s.publish(EventTurnEnd, end)
	s.save()
	if !stopped {
		var reason string
		if res != nil {
			reason = res.StopReason
		}
		errText, _ := end["error"].(string)
		s.goalTurnEnded(p, reason, errText)
		s.flushNotes()
		if err == nil && res.StopReason == acp.StopEndTurn {
			s.mu.Lock()
			s.compactCheck = true // autoCompact looks at the context now
			s.mu.Unlock()
		}
	}
}

// blocks turns a prompt into ACP content. Images go as image blocks when
// the agent takes them; otherwise they are copied into the working tree
// under .paddock/attachments and linked. Files are embedded when the
// agent accepts embedded context and they are small text, else linked.
func (s *Session) blocks(p PromptRecord, info *acp.InitializeResponse) ([]acp.ContentBlock, error) {
	var caps acp.PromptCapabilities
	if info != nil {
		caps = info.AgentCapabilities.PromptCapabilities
	}
	dir := s.Meta().Dir
	var out []acp.ContentBlock
	if p.Text != "" {
		out = append(out, acp.TextBlock(p.Text))
	}
	for _, img := range p.Images {
		a, data, err := s.m.att.Get(img.Hash)
		if err != nil {
			return nil, err
		}
		if caps.Image {
			out = append(out, acp.ImageBlock(base64.StdEncoding.EncodeToString(data), a.Mime))
			continue
		}
		rel := filepath.Join(worktree.DirName, "attachments", filepath.Base(a.Path))
		dst := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return nil, err
		}
		out = append(out, acp.LinkBlock(fileURI(dst), filepath.Base(dst)),
			acp.TextBlock("(Image attached at "+rel+"; this agent cannot take images inline.)"))
	}
	for _, f := range p.Files {
		path, err := acp.Confine(dir, f)
		if err != nil {
			return nil, err
		}
		fi, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		mt := mime.TypeByExtension(filepath.Ext(path))
		if caps.EmbeddedContext && fi.Size() <= 256<<10 {
			if b, err := os.ReadFile(path); err == nil && isText(b) {
				if mt == "" {
					mt = "text/plain"
				}
				out = append(out, acp.ResourceBlock(fileURI(path), mt, string(b)))
				continue
			}
		}
		out = append(out, acp.LinkBlock(fileURI(path), filepath.Base(path)))
	}
	if len(out) == 0 {
		return nil, errors.New("empty prompt")
	}
	return out, nil
}

// What a cancel does with the prompts that wait.
const (
	cancelDrop  = iota // drop them (the turn's owner gives up: a workflow, the CLI)
	cancelPause        // keep them, paused until the user resumes or sends (the Stop button)
	cancelKeep         // keep them going: the next one runs once the turn has stopped
)

// cancel stops the current turn; queue says what becomes of the waiting
// prompts.
func (s *Session) cancel(queue int) error {
	waited := s.endAllowanceWait("cancelled")
	s.mu.Lock()
	if len(s.queue) > 0 && queue != cancelKeep {
		if queue == cancelDrop {
			s.queue = nil
		} else {
			s.paused = true
		}
		s.publishQueueLocked()
	}
	c, sid, running := s.client, s.meta.ACPSession, s.running
	s.mu.Unlock()
	if waited && !running {
		return nil // no turn ran: the wait was what there was to stop
	}
	if c == nil || sid == "" {
		return errors.New("session not started")
	}
	return c.Cancel(sid)
}

// SessionUpdate implements acp.Handler.
func (s *Session) SessionUpdate(n acp.SessionNotification) {
	if s.loading.Load() {
		return // history the agent replays is already in our log
	}
	switch n.Update.Kind {
	case acp.UpdateSessionInfo:
		if n.Update.Title != "" {
			s.mu.Lock()
			if !s.meta.TitleKept {
				s.meta.Title = n.Update.Title
			}
			s.mu.Unlock()
		}
	case acp.UpdateToolCall, acp.UpdateToolCallUpdate:
		if tc := n.Update.ToolCall; tc != nil && tc.ToolCallID != "" {
			s.rememberCall(*tc)
			for _, c := range tc.Content {
				s.keepImage(c.Content)
			}
		}
	case acp.UpdateAgentMessage:
		s.keepImage(n.Update.Content)
	case acp.UpdateUsage:
		if u := n.Update.Usage; u != nil {
			s.mu.Lock()
			s.ctxUsed, s.ctxSize = u.Used, u.Size
			s.mu.Unlock()
		}
	case acp.UpdateCommands:
		s.noteCommands(n.Update.Commands)
	case acp.UpdateAsyncTaskSpawned, acp.UpdateAsyncTaskProgress, acp.UpdateAsyncTaskState:
		s.noteTask(n.Update.Kind, n.Update.Task)
	}
	s.goalUpdate(n.Update)
	s.publish(EventUpdate, n)
	if n.Update.Kind == acp.UpdateCurrentMode && n.Update.ModeID != "" {
		s.agentModeUpdate(n.Update.ModeID)
	}
}

// TermOutput is the data of a "terminal_output" event: what an ACP
// terminal wrote since the last one, and how it ended with the last.
type TermOutput struct {
	Terminal string          `json:"terminal"`
	Output   string          `json:"output,omitempty"`
	Exit     *acp.ExitStatus `json:"exit,omitempty"`
}

// TerminalOutput implements acp.TerminalWatcher: the output of the
// agent's terminals goes in the log, for the conversation to show under
// the tool call that runs them.
func (s *Session) TerminalOutput(sessionID, terminalID, out string, exit *acp.ExitStatus) {
	s.publish(EventTermOutput, TermOutput{Terminal: terminalID, Output: out, Exit: exit})
}

// keepImage stores an image the agent shows (in a message or a tool's
// result) as an attachment, before its event is told: who folds the event
// names the image by the hash of its bytes and reads it from there.
func (s *Session) keepImage(b *acp.ContentBlock) {
	if b == nil || b.Type != acp.BlockImage || b.Data == "" {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(b.Data)
	if err != nil {
		return
	}
	if _, err := s.m.SaveAttachment(raw, b.MimeType); err != nil {
		s.m.log.Warn("agent image not kept", "session", s.meta.ID, "err", err)
	}
}

// rememberCall keeps a tool call's latest fields: a permission request
// often carries only its id, title and input.
func (s *Session) rememberCall(tc acp.ToolCall) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.calls[tc.ToolCallID]
	if !ok && len(s.calls) >= 512 {
		clear(s.calls)
	}
	s.calls[tc.ToolCallID] = mergeCall(old, tc)
}

// mergeCall fills b's empty fields from a.
func mergeCall(a, b acp.ToolCall) acp.ToolCall {
	if b.Title == "" {
		b.Title = a.Title
	}
	if b.Kind == "" {
		b.Kind = a.Kind
	}
	if b.Status == "" {
		b.Status = a.Status
	}
	if len(b.Content) == 0 {
		b.Content = a.Content
	}
	if len(b.Locations) == 0 {
		b.Locations = a.Locations
	}
	if len(b.RawInput) == 0 || string(b.RawInput) == "{}" {
		b.RawInput = a.RawInput
	}
	if len(b.Meta) == 0 {
		b.Meta = a.Meta
	}
	return b
}

func (s *Session) knownCall(tc acp.ToolCall) acp.ToolCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.calls[tc.ToolCallID]; ok && tc.ToolCallID != "" {
		return mergeCall(old, tc)
	}
	return tc
}

// newApproval describes a request of this session.
func (s *Session) newApproval(meta Meta, typ string, tc acp.ToolCall, opts []acp.PermissionOption) *Approval {
	pm := meta.PermissionMode
	if pm == "" {
		pm = ModeAsk
	}
	a := &Approval{ID: newID(), Session: meta.ID, Type: typ, ToolCall: tc, Options: opts, Created: time.Now().UTC(),
		Agent: meta.Agent, AgentName: meta.AgentName, Node: meta.Node, PermissionMode: pm,
		Facts: ExtractFacts(tc, meta.Dir), ch: make(chan verdict, 1)}
	if a.Options == nil {
		a.Options = []acp.PermissionOption{}
	}
	s.m.enrich(a)
	return a
}

// RequestPermission implements acp.Handler. The request is answered by
// the session's mode or a rule when they say so (never when the guard
// flags it); otherwise it waits in the queue until a client answers it
// or the turn is cancelled.
func (s *Session) RequestPermission(ctx context.Context, req acp.RequestPermissionRequest) (acp.PermissionOutcome, error) {
	meta := s.Meta()
	tc := s.knownCall(req.ToolCall)
	a := s.newApproval(meta, ApprovalPermission, tc, req.Options)
	if q := choicesQuestion(a.Facts, tc, req.Options); q != nil {
		a.Type, a.Question = ApprovalQuestion, q
	} else if mr := s.agentModeRequest(a.Facts, tc, req.Options, a.PermissionMode); mr != nil {
		a.Type, a.Mode = ApprovalMode, mr
	} else {
		a.Danger = s.m.guard.Check(a.Facts, guardScope(meta))
	}
	if meta.SideOf != "" || meta.Role == RoleSecretary || meta.Role == RoleAdvisor {
		v := decideSide(a)
		switch meta.Role {
		case RoleSecretary:
			v = decideSecretary(meta, a)
		case RoleAdvisor:
			v = decideAdvisor(meta, a)
		}
		s.publish(EventPermission, a)
		s.publish(EventResolved, v.res)
		return v.outcome, nil
	}
	if v := s.m.decide(meta, a, s.agent, s.availModes()); v != nil {
		s.publish(EventPermission, a)
		s.publish(EventResolved, v.res)
		return v.outcome, nil
	}
	v, err := s.wait(ctx, a)
	if err != nil {
		return acp.Cancelled(), err
	}
	rejected := strings.HasPrefix(v.res.Kind, "reject")
	if a.Type == ApprovalMode && !rejected && v.mode != "" {
		s.agentGrant(a, v)
	}
	if rejected && v.res.Reason != "" {
		s.addNote(denyNote(a, v.res.Reason))
	}
	return v.outcome, nil
}

// agentGrant applies an approved request of the agent's own (e.g.
// ExitPlanMode) before the agent hears the answer: the agent switches
// itself to the option's mode, which Paddock then expects.
func (s *Session) agentGrant(a *Approval, v verdict) {
	avail := s.availModes()
	want := agentModeFor(s.agent, v.mode, avail)
	if pick([]string{v.outcome.OptionID}, avail) != "" {
		want = v.outcome.OptionID // the option is a mode id the agent switches to
	}
	s.mu.Lock()
	prev := s.meta.PermissionMode
	if prev == "" {
		prev = ModeAsk
	}
	s.meta.PermissionMode = v.mode
	if want != "" {
		s.wantMode = want
	}
	var g *ModeGrant
	if v.dur > 0 {
		g = &ModeGrant{Mode: v.mode, Previous: a.Mode.From, Reason: a.Mode.Reason, Approval: a.ID, Granted: time.Now().UTC()}
		g.Until = g.Granted.Add(v.dur)
		id := a.ID
		s.grantTimer = time.AfterFunc(v.dur, func() { _, _ = s.endGrant(id, "expire") })
	}
	s.meta.ModeGrant = g
	ev := ModeEvent{PermissionMode: v.mode, AgentMode: want, Previous: prev, Grant: g, Cause: "grant"}
	s.mu.Unlock()
	s.publish(EventMode, ev)
	s.save()
}

// wait queues a and waits for its answer (or ctx).
func (s *Session) wait(ctx context.Context, a *Approval) (verdict, error) {
	s.m.addApproval(a)
	defer s.m.removeApproval(a.ID)
	s.publish(EventPermission, a)
	s.mu.Lock()
	s.pending++
	s.mu.Unlock()
	s.setStatus(StatusWaiting, "")
	defer func() {
		s.mu.Lock()
		s.pending--
		left, stopped, running := s.pending, s.stopped, s.running
		s.mu.Unlock()
		defer s.poke() // a compaction the question held back runs now
		if left == 0 && !stopped {
			// A request withdrawn by a cancel can end after its turn has:
			// the session is idle then, not running.
			if running {
				s.setStatus(StatusRunning, "")
			} else {
				s.setStatus(StatusIdle, "")
			}
		}
	}()
	select {
	case v := <-a.ch:
		s.publish(EventResolved, v.res)
		return v, nil
	case <-ctx.Done():
		s.publish(EventResolved, Resolution{ID: a.ID, Type: a.Type, Outcome: "cancelled"})
		return verdict{}, ctx.Err()
	}
}

// Elicit implements acp.Elicitor: the agent's question waits in the queue
// like a permission request (rules and modes never answer it).
func (s *Session) Elicit(ctx context.Context, req acp.ElicitationRequest) (acp.ElicitationResponse, error) {
	meta := s.Meta()
	tc := s.knownCall(acp.ToolCall{ToolCallID: req.ToolCallID})
	if tc.Title == "" {
		tc.Title = req.Message
	}
	a := s.newApproval(meta, ApprovalQuestion, tc, nil)
	a.Question = questionFromElicitation(req)
	if meta.SideOf != "" || meta.Role == RoleSecretary || meta.Role == RoleAdvisor {
		// A side thread asks no one (decideSide), nor does the secretary:
		// it asks the person in its own reply; nor does an advisor, which
		// answers with what it can read.
		res := Resolution{ID: a.ID, Type: a.Type, Outcome: "decline", Auto: true, By: "side", Reason: "a side question asks no one; answer with what you can read"}
		switch meta.Role {
		case RoleSecretary:
			res.By, res.Reason = RoleSecretary, "the secretary asks the person in its own reply, not with a question card"
		case RoleAdvisor:
			res.By, res.Reason = RoleAdvisor, "the advisor asks no one: it answers with what it can read"
		}
		s.publish(EventPermission, a)
		s.publish(EventResolved, res)
		return acp.ElicitationResponse{Action: "decline"}, nil
	}
	v, err := s.wait(ctx, a)
	if err != nil {
		return acp.ElicitationResponse{Action: "cancel"}, err
	}
	if v.elicit == nil {
		return acp.ElicitationResponse{Action: "cancel"}, nil
	}
	if v.elicit.Action == "decline" && v.res.Reason != "" {
		s.addNote(denyNote(a, v.res.Reason))
	}
	return *v.elicit, nil
}

// ElicitationComplete implements acp.Elicitor: a url question finished on
// the agent's side, so its card goes.
func (s *Session) ElicitationComplete(n acp.ElicitationComplete) {
	if n.ElicitationID == "" {
		return
	}
	id := s.Meta().ID
	s.m.mu.Lock()
	var hit *Approval
	for k, a := range s.m.approvals {
		if a.Session == id && a.Question != nil && a.Question.ElicitationID == n.ElicitationID {
			hit = a
			delete(s.m.approvals, k)
			break
		}
	}
	s.m.mu.Unlock()
	if hit != nil {
		hit.ch <- verdict{elicit: &acp.ElicitationResponse{Action: "accept"}, res: Resolution{ID: hit.ID, Type: hit.Type, Outcome: "completed", By: "agent"}}
	}
}

// startMode puts a starting agent in the session's mode.
func (s *Session) startMode(ctx context.Context, c *acp.Client, sid string) {
	meta := s.Meta()
	var avail []acp.SessionMode
	cur := ""
	if st := c.Modes(sid); st != nil {
		avail, cur = st.AvailableModes, st.CurrentModeID
	}
	want := meta.Mode
	pm := meta.PermissionMode
	if pm == "" && want == "" {
		// Paddock decides: the agent's own default (Claude Code's
		// permissions.defaultMode) never becomes the session's mode.
		pm = ModeAsk
	}
	if pm != "" {
		want = agentModeFor(s.agent, pm, avail)
	} else if want != "" {
		pm = unifiedFor(s.agent, want, avail)
	}
	if want != "" && want != cur {
		s.mu.Lock()
		s.wantMode = want
		s.mu.Unlock()
		err := c.SetMode(ctx, sid, want)
		if err != nil {
			err = c.SetMode(ctx, sid, want) // once more
		}
		if err != nil {
			s.publish(EventNotice, map[string]string{"message": "The agent is in " + cur + ", not the " + want + " Paddock chose: " + err.Error()})
			want = cur
			pm = unifiedFor(s.agent, cur, avail) // what is in force
		}
	} else if want == "" {
		want = cur
		if pm == "" {
			pm = unifiedFor(s.agent, cur, avail)
		}
	}
	if pm == "" {
		pm = ModeAsk
	}
	s.syncPlan(ctx, c, sid, pm)
	s.mu.Lock()
	s.wantMode = want
	s.meta.Mode, s.meta.PermissionMode = want, pm
	ev := ModeEvent{PermissionMode: pm, AgentMode: want, Cause: "start"}
	s.mu.Unlock()
	s.publish(EventMode, ev)
}

// PromptTitle is a conversation's title made from a prompt: its first
// line, or for a team agent's first prompt the first line of its task (what
// follows "## Task", after Paddock's brief); none for a note of Paddock's
// own ("[Paddock …]": team messages, reports).
func PromptTitle(text string) string {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "[Paddock") {
		return ""
	}
	if strings.HasPrefix(t, "You are ") {
		if _, task, ok := strings.Cut(t, "\n\n## Task\n\n"); ok {
			t = task
		}
	}
	return firstLine(t, 80)
}

func firstLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > max {
		s = string(r[:max]) + "…"
	}
	return s
}

func fileURI(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

func isText(b []byte) bool {
	return !strings.ContainsRune(string(b[:min(len(b), 8000)]), 0)
}
