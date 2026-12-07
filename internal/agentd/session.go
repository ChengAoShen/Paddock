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
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/acp"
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
}

// PromptRecord is how a prompt is logged: images by attachment hash.
type PromptRecord struct {
	Text string `json:"text"`
	// Context is text Paddock sent before the prompt (an extension's
	// PromptPrefix: unread team messages, a rewind note).
	Context string       `json:"context,omitempty"`
	Images  []Attachment `json:"images,omitempty"`
	Files   []string     `json:"files,omitempty"`
}

// Approval is a pending permission request any client may answer.
type Approval struct {
	ID       string                 `json:"id"`
	Session  string                 `json:"session"`
	ToolCall acp.ToolCall           `json:"tool_call"`
	Options  []acp.PermissionOption `json:"options"`
	Created  time.Time              `json:"created"`
	ch       chan acp.PermissionOutcome
}

// Resolution is how a permission request ended.
type Resolution struct {
	ID       string `json:"id"`
	Outcome  string `json:"outcome"` // selected | cancelled
	OptionID string `json:"option_id,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Auto     bool   `json:"auto,omitempty"`
}

// Session is a live agent session. It runs on its own, independent of
// any client: clients subscribe to its events and send it prompts.
type Session struct {
	m        *Manager
	agent    Agent
	envExtra map[string]string // from the create request; not persisted (may hold secrets)

	mu      sync.Mutex
	saveMu  sync.Mutex
	meta    Meta
	client  *acp.Client
	log     *os.File
	seq     int64
	subs    map[chan Event]struct{}
	queue   []PromptRecord
	ready   bool
	stopped bool
	pending int // permission requests waiting

	wake    chan struct{}
	quit    chan struct{}
	loading atomic.Bool // session/load is replaying history
}

func newSession(m *Manager, a Agent, meta Meta) (*Session, error) {
	f, last, err := m.store.openLog(meta.ID)
	if err != nil {
		return nil, err
	}
	return &Session{m: m, agent: a, meta: meta, log: f, seq: last, subs: map[chan Event]struct{}{},
		wake: make(chan struct{}, 1), quit: make(chan struct{})}, nil
}

// Meta is a copy of the session's description.
func (s *Session) Meta() Meta {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.meta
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
	raw, _ := json.Marshal(map[string]string{"status": status, "error": errMsg})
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
	s.mu.Lock()
	s.meta.Updated = time.Now().UTC()
	meta := s.meta
	s.mu.Unlock()
	if err := s.m.store.Save(meta); err != nil {
		s.m.log.Warn("session save failed", "session", meta.ID, "err", err)
	}
}

func (s *Session) fail(err error) {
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
	gateway := ""
	if meta.Gateway {
		gateway = s.m.opts.Gateway
	}
	client, err := acp.Start(acp.Options{
		Command: s.agent.Command, Args: s.agent.Args,
		Env: s.agent.env(meta.ID, gateway, s.envExtra),
		// A Claude Code adapter refuses to start inside another Claude
		// Code session; agentd sessions are top-level.
		Unset:   []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT"},
		Dir:     meta.Dir,
		Handler: s,
		Stderr:  logf,
		Log:     s.m.log,
	})
	if err != nil {
		logf.Close()
		s.fail(fmt.Errorf("%w (install: %s)", err, s.agent.Install))
		return
	}
	go func() { <-client.Done(); logf.Close() }()
	s.mu.Lock()
	s.client = client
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
		_, err = client.LoadSession(ctx, acp.LoadSessionRequest{SessionID: meta.ACPSession, Cwd: meta.Dir, McpServers: s.m.mcpServers(meta)})
		s.loading.Store(false)
		if err != nil {
			s.publish(EventNotice, map[string]string{"message": "could not reload the agent's session, starting a new one: " + err.Error()})
		}
	} else if resume {
		err = errors.New("agent cannot reload sessions")
		s.publish(EventNotice, map[string]string{"message": "the agent cannot reload its earlier session; continuing in a new one without its history"})
	}
	if !resume || err != nil {
		res, err := s.newACPSession(ctx, client, info, meta.Dir)
		if err != nil {
			s.fail(err)
			return
		}
		s.mu.Lock()
		s.meta.ACPSession = res.SessionID
		s.mu.Unlock()
	}
	sid := s.Meta().ACPSession
	if meta.Mode != "" {
		if err := client.SetMode(ctx, sid, meta.Mode); err != nil {
			s.publish(EventNotice, map[string]string{"message": "mode not set: " + err.Error()})
		}
	}
	if meta.Model != "" {
		if err := client.SetModel(ctx, sid, meta.Model); err != nil {
			s.publish(EventNotice, map[string]string{"message": "model not set: " + err.Error()})
		}
	}
	if meta.Effort != "" {
		if err := setEffort(ctx, client, sid, meta.Effort); err != nil {
			s.publish(EventNotice, map[string]string{"message": "effort not set: " + err.Error()})
		}
	}
	models, current := client.Models(sid)
	s.publish(EventReady, map[string]any{
		"agent":        info.AgentInfo,
		"capabilities": info.AgentCapabilities,
		"acp_session":  sid,
		"modes":        client.Modes(sid),
		"models":       models,
		"model":        current,
	})
	s.mu.Lock()
	s.ready = true
	s.mu.Unlock()
	s.save()
	s.setStatus(StatusIdle, "")
	go s.loop()
	s.poke()
}

// newACPSession opens a session, signing in first if the agent asks.
func (s *Session) newACPSession(ctx context.Context, c *acp.Client, info *acp.InitializeResponse, dir string) (*acp.NewSessionResponse, error) {
	req := acp.NewSessionRequest{Cwd: dir, McpServers: s.m.mcpServers(s.Meta())}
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
	if err := c.Authenticate(ctx, method); err != nil {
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
	for ch := range s.subs {
		delete(s.subs, ch)
		close(ch)
	}
	if s.log != nil {
		s.log.Close()
		s.log = nil
	}
	c := s.client
	s.mu.Unlock()
	if c != nil {
		go c.Close()
	}
	s.m.forget(s)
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
	s.setStatus(StatusStopped, "")
	s.shutdown()
	if c != nil {
		_ = c.Close()
	}
}

// enqueue adds a prompt; it runs once the agent is ready and earlier
// prompts are done.
func (s *Session) enqueue(p PromptRecord) error {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return errors.New("session is not running; resume it first")
	}
	s.queue = append(s.queue, p)
	s.mu.Unlock()
	s.poke()
	return nil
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
	if !s.ready || s.stopped || len(s.queue) == 0 {
		return PromptRecord{}, false
	}
	p := s.queue[0]
	s.queue = s.queue[1:]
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
	s.mu.Lock()
	s.meta.Turns++
	n := s.meta.Turns
	meta := s.meta
	c := s.client
	if s.meta.Title == "" {
		s.meta.Title = firstLine(p.Text, 80)
	}
	s.mu.Unlock()
	if worktree.IsRepo(meta.Dir) {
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
			blocks = append([]acp.ContentBlock{acp.TextBlock(pre)}, blocks...)
		}
	}
	s.publish(EventPrompt, p)
	s.setStatus(StatusRunning, "")
	res, err := c.Prompt(context.Background(), meta.ACPSession, blocks)
	end := map[string]string{}
	if err != nil {
		end["error"] = err.Error()
	} else {
		end["stop_reason"] = res.StopReason
	}
	s.publish(EventTurnEnd, end)
	s.save()
	s.mu.Lock()
	stopped := s.stopped
	s.mu.Unlock()
	if !stopped {
		s.setStatus(StatusIdle, "")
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

// cancel stops the current turn and drops queued prompts.
func (s *Session) cancel() error {
	s.mu.Lock()
	s.queue = nil
	c, sid := s.client, s.meta.ACPSession
	s.mu.Unlock()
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
	if n.Update.Kind == acp.UpdateSessionInfo && n.Update.Title != "" {
		s.mu.Lock()
		s.meta.Title = n.Update.Title
		s.mu.Unlock()
	}
	s.publish(EventUpdate, n)
}

// RequestPermission implements acp.Handler: the request waits in the
// approval queue until a client answers or the turn is cancelled.
func (s *Session) RequestPermission(ctx context.Context, req acp.RequestPermissionRequest) (acp.PermissionOutcome, error) {
	a := &Approval{ID: newID(), Session: s.meta.ID, ToolCall: req.ToolCall, Options: req.Options, Created: time.Now().UTC(),
		ch: make(chan acp.PermissionOutcome, 1)}
	if s.Meta().AutoApprove {
		o, ok := acp.PickOption(req.Options, acp.AllowOnce)
		if ok {
			s.publish(EventPermission, a)
			s.publish(EventResolved, Resolution{ID: a.ID, Outcome: "selected", OptionID: o.OptionID, Kind: o.Kind, Auto: true})
			return acp.Selected(o.OptionID), nil
		}
	}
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
		left, stopped := s.pending, s.stopped
		s.mu.Unlock()
		if left == 0 && !stopped {
			s.setStatus(StatusRunning, "")
		}
	}()
	select {
	case out := <-a.ch:
		r := Resolution{ID: a.ID, Outcome: out.Outcome, OptionID: out.OptionID}
		for _, o := range req.Options {
			if o.OptionID == out.OptionID {
				r.Kind = o.Kind
			}
		}
		s.publish(EventResolved, r)
		return out, nil
	case <-ctx.Done():
		s.publish(EventResolved, Resolution{ID: a.ID, Outcome: "cancelled"})
		return acp.Cancelled(), ctx.Err()
	}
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
