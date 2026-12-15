package agentd

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"paddock/internal/netproxy"
	"paddock/internal/shellenv"
	"paddock/internal/worktree"
)

// TermRequest starts a terminal of a session.
type TermRequest struct {
	// Name is "agent" (the agent's own interface; starting it switches
	// the session to terminal mode), "shell", or a name for another
	// shell. Default "agent" for kind agent, else "shell".
	Name string `json:"name,omitempty"`
	// Kind is agent or shell; default from Name.
	Kind string `json:"kind,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
	// SignIn, for a machine terminal, runs a program's own login command
	// in Home, a sign-in home Paddock made for an account of that kind
	// (providers.ProgramHomes; signin.State's Kind and Home): signin.go.
	SignIn string `json:"signin,omitempty"`
	Home   string `json:"home,omitempty"`
}

var termName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

func (r *TermRequest) normalize() error {
	if r.Name == "" {
		r.Name = r.Kind
	}
	if r.Name == "" {
		r.Name = TermAgent
	}
	if !termName.MatchString(r.Name) {
		return fmt.Errorf("bad terminal name %q", r.Name)
	}
	if r.Kind == "" {
		r.Kind = TermShell
		if r.Name == TermAgent {
			r.Kind = TermAgent
		}
	}
	switch {
	case r.Kind == TermAgent && r.Name != TermAgent:
		return errors.New(`the agent's terminal is named "agent"`)
	case r.Kind == TermShell && r.Name == TermAgent:
		return errors.New(`"agent" is the agent's terminal; name the shell otherwise`)
	case r.Kind != TermAgent && r.Kind != TermShell:
		return fmt.Errorf("terminal kind must be agent or shell, not %q", r.Kind)
	}
	if r.Cols <= 0 || r.Rows <= 0 {
		r.Cols, r.Rows = 80, 24
	}
	r.Cols, r.Rows = min(r.Cols, 1000), min(r.Rows, 1000)
	return nil
}

func termKey(session, name string) string { return session + "/" + name }

// MachineTerm is the session id of a machine's own terminals (a shell in
// the home folder, no agent session): "machine" here, "machine@<node>" on
// another machine.
const MachineTerm = "machine"

func (m *Manager) term(session, name string) *Term {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.terms[termKey(session, name)]
}

// agentTermRunning reports whether a session's agent runs in its terminal.
func (m *Manager) agentTermRunning(id string) bool {
	t := m.term(id, TermAgent)
	return t != nil && t.Running()
}

// termStatus corrects the recorded status of a session that is not live
// in this process: terminal mode only lasts while its terminal runs.
func (m *Manager) termStatus(meta Meta) Meta {
	if meta.Status == StatusTerminal && !m.agentTermRunning(meta.ID) {
		meta.Status = StatusExited
	}
	return meta
}

// Terminals lists a session's terminals (running and finished ones not
// yet replaced or removed).
func (m *Manager) Terminals(ctx context.Context, id string) ([]TermInfo, error) {
	if r := m.remote(id); r != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return nil, err
		}
		var list []TermInfo
		if err := api.Do(ctx, "GET", "/v1/sessions/"+local+"/terminals", nil, &list); err != nil {
			return nil, err
		}
		for i := range list {
			list[i].Session = id
		}
		return list, nil
	}
	if _, err := m.Session(id); err != nil {
		return nil, err
	}
	m.mu.Lock()
	var ts []*Term
	for k, t := range m.terms {
		if strings.HasPrefix(k, id+"/") {
			ts = append(ts, t)
		}
	}
	m.mu.Unlock()
	out := []TermInfo{}
	for _, t := range ts {
		out = append(out, t.Info())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return out, nil
}

// StartTerminal starts a session's terminal, or returns the one running
// under that name. Starting the "agent" terminal switches the session to
// terminal mode (see SetView).
func (m *Manager) StartTerminal(ctx context.Context, id string, req TermRequest) (TermInfo, error) {
	if err := req.normalize(); err != nil {
		return TermInfo{}, badRequest(err)
	}
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return TermInfo{}, err
		}
		var info TermInfo
		if err := api.Do(ctx, "POST", "/v1/sessions/"+local+"/terminals", req, &info); err != nil {
			return info, err
		}
		info.Session = id
		return info, nil
	}
	if t := m.term(id, req.Name); t != nil && t.Running() {
		return t.Info(), nil
	}
	if id == MachineTerm || strings.HasPrefix(id, MachineTerm+"@") {
		// the machine's own shell, in the home folder, with no session
		if req.Kind == TermAgent {
			return TermInfo{}, badRequest(errors.New("a machine terminal is a shell"))
		}
		if req.SignIn != "" {
			return m.signInTerminal(id, req)
		}
		shell, args := m.opts.Shell, m.opts.ShellArgs
		if shell == "" {
			shell, args = defaultShell()
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return TermInfo{}, err
		}
		t, _, err := m.startTerm(TermInfo{Session: id, Name: req.Name, Kind: TermShell, Command: shell, Args: args, Dir: home, Cols: req.Cols, Rows: req.Rows}, netproxy.Apply(termEnv(nil, ""), m.opts.Gateway), nil)
		if err != nil {
			return TermInfo{}, err
		}
		return t.Info(), nil
	}
	if req.Kind == TermAgent {
		t, err := m.enterTerminal(ctx, id, req.Cols, req.Rows)
		if err != nil {
			return TermInfo{}, err
		}
		return t.Info(), nil
	}
	meta, err := m.Session(id)
	if err != nil {
		return TermInfo{}, err
	}
	shell, args := m.opts.Shell, m.opts.ShellArgs
	if shell == "" {
		shell, args = defaultShell()
	}
	env := netproxy.Apply(termEnv(nil, id), m.opts.Gateway) // this machine's proxy setting
	t, _, err := m.startTerm(TermInfo{Session: id, Name: req.Name, Kind: TermShell, Command: shell, Args: args, Dir: meta.Dir, Cols: req.Cols, Rows: req.Rows}, env, nil)
	if err != nil {
		return TermInfo{}, err
	}
	return t.Info(), nil
}

// startTerm starts a program in a pseudo-terminal and registers it,
// replacing a finished terminal of the same name.
func (m *Manager) startTerm(info TermInfo, env []string, onExit func(*Term, bool)) (*Term, bool, error) {
	if fi, err := os.Stat(info.Dir); err != nil || !fi.IsDir() {
		return nil, false, fmt.Errorf("%s is not a directory", info.Dir)
	}
	p, err := startPTY(ptySpec{Command: info.Command, Args: info.Args, Env: env, Dir: info.Dir, Cols: info.Cols, Rows: info.Rows})
	if err != nil {
		return nil, false, fmt.Errorf("start %s: %w", info.Command, err)
	}
	info.Started = time.Now().UTC()
	key := termKey(info.Session, info.Name)
	m.mu.Lock()
	if existing := m.terms[key]; existing != nil && existing.Running() {
		m.mu.Unlock()
		// This process never owned the slot, so it has no exit callback.
		newTerm(info, p, m.opts.Scrollback, nil).Kill()
		return existing, false, nil
	}
	t := newTerm(info, p, m.opts.Scrollback, onExit)
	m.terms[key] = t
	m.mu.Unlock()
	m.log.Info("terminal started", "session", info.Session, "name", info.Name, "command", info.Command, "pid", p.Pid())
	return t, true, nil
}

// termEnv is the environment of a terminal's program: this process's,
// with extra, a terminal type, and without the markers that make Claude
// Code refuse to start inside another Claude Code.
func termEnv(extra []string, session string) []string {
	drop := map[string]bool{"CLAUDECODE": true, "CLAUDE_CODE_ENTRYPOINT": true, "TERM": true, "COLORTERM": true}
	for _, kv := range extra {
		k, _, _ := strings.Cut(kv, "=")
		drop[k] = true
	}
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[k] && !shellenv.ParentSession(k) {
			out = append(out, kv)
		}
	}
	out = append(out, extra...)
	return append(out, "TERM=xterm-256color", "COLORTERM=truecolor", "PADDOCK_SESSION="+session)
}

// KillTerminal ends a terminal's program and forgets the terminal.
// Killing the agent's terminal leaves terminal mode without restarting
// the agent over ACP (SetView "conversation" does that).
func (m *Manager) KillTerminal(ctx context.Context, id, name string) error {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return err
		}
		return api.Do(ctx, "DELETE", "/v1/sessions/"+local+"/terminals/"+name, nil, nil)
	}
	t := m.term(id, name)
	if t == nil {
		return notFound(fmt.Errorf("no terminal %s in session %s", name, id))
	}
	t.Kill()
	m.mu.Lock()
	if m.terms[termKey(id, name)] == t {
		delete(m.terms, termKey(id, name))
	}
	m.mu.Unlock()
	return nil
}

// ResizeTerminal sets a terminal's size.
func (m *Manager) ResizeTerminal(ctx context.Context, id, name string, cols, rows int) error {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return err
		}
		return api.Do(ctx, "POST", "/v1/sessions/"+local+"/terminals/"+name+"/resize", map[string]int{"cols": cols, "rows": rows}, nil)
	}
	t := m.term(id, name)
	if t == nil {
		return notFound(fmt.Errorf("no terminal %s in session %s", name, id))
	}
	return t.Resize(cols, rows, nil)
}

// closeTerms kills every terminal (agentd is stopping).
func (m *Manager) closeTerms() {
	m.mu.Lock()
	var all []*Term
	for _, t := range m.terms {
		all = append(all, t)
	}
	m.mu.Unlock()
	for _, t := range all {
		t.mu.Lock()
		t.onExit = nil // agentd is going away: no switching back
		t.mu.Unlock()
		t.Kill()
	}
}

// ---- terminal mode ----

// Views of a session.
const (
	ViewConversation = "conversation"
	ViewTerminal     = "terminal"
)

// ViewRequest switches a session between conversation and terminal mode.
type ViewRequest struct {
	View string `json:"view"` // conversation | terminal
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

// SetView switches a session to terminal mode — its ACP agent stops and
// the agent's own interface starts in the session's "agent" terminal,
// resuming the same conversation when the agent can — or back to
// conversation mode: the interface is closed and the agent restarts over
// ACP, loading the conversation (session/load), turns made in the
// terminal included.
func (m *Manager) SetView(ctx context.Context, id string, req ViewRequest) (Meta, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return Meta{}, err
		}
		var meta Meta
		if err := api.Do(ctx, "POST", "/v1/sessions/"+local+"/view", req, &meta); err != nil {
			return Meta{}, err
		}
		// The node's answer is current; the Hub's copy catches up.
		node := strings.TrimSuffix(id, "_"+local)
		meta.ID, meta.Node, meta.MCP = id, node, nil
		return meta, nil
	}
	switch req.View {
	case ViewTerminal:
		if req.Cols <= 0 || req.Rows <= 0 {
			req.Cols, req.Rows = 80, 24
		}
		if t := m.term(id, TermAgent); t == nil || !t.Running() {
			if _, err := m.enterTerminal(ctx, id, req.Cols, req.Rows); err != nil {
				return Meta{}, err
			}
		}
		return m.Session(id)
	case ViewConversation, "":
		wasTerm := m.agentTermRunning(id)
		if t := m.term(id, TermAgent); t != nil && t.Running() {
			t.Kill() // its exit handler records the session back in conversation mode
		}
		meta, err := m.Resume(ctx, id)
		if err == nil && wasTerm {
			m.Publish(id, EventTerminal, map[string]string{"view": ViewConversation})
		}
		return meta, err
	}
	return Meta{}, badRequest(fmt.Errorf("view must be %q or %q", ViewConversation, ViewTerminal))
}

// tuiArgs builds the agent interface's command line for a session; id
// is the conversation to continue (or to start, with resume false).
func tuiArgs(tui *TUI, meta Meta, id string, resume bool, gateway string) []string {
	args := append([]string(nil), tui.Args...)
	r := strings.NewReplacer("{session}", id, "{model}", meta.Model, "{gateway}", gateway, "{paddock}", meta.ID)
	add := func(list []string) {
		for _, a := range list {
			args = append(args, r.Replace(a))
		}
	}
	if id != "" {
		if resume {
			add(tui.Resume)
		} else {
			add(tui.New)
		}
	}
	if meta.Model != "" && meta.Model != "default" {
		add(tui.Model)
	}
	if gateway != "" {
		add(tui.Gateway)
	}
	return args
}

// enterTerminal switches a local session to terminal mode.
func (m *Manager) enterTerminal(ctx context.Context, id string, cols, rows int) (*Term, error) {
	meta, err := m.Session(id)
	if err != nil {
		return nil, err
	}
	a, ok := m.reg.Get(meta.Agent)
	if !ok {
		return nil, fmt.Errorf("unknown agent %q", meta.Agent)
	}
	if a.TUI == nil || a.TUI.Command == "" {
		return nil, fmt.Errorf("%s has no terminal interface configured (agents.json \"tui\")", a.Name)
	}
	s := m.get(id)
	wasLive := s != nil
	if s != nil {
		switch st := s.Meta().Status; st {
		case StatusRunning, StatusWaiting:
			return nil, errors.New("a turn is running; cancel it or let it finish before switching to terminal mode")
		case StatusStarting:
			return nil, errors.New("the agent is still starting; try again in a moment")
		}
		meta = s.Meta()
	}
	conv, resume := meta.ACPSession, meta.ACPSession != ""
	if resume && len(a.TUI.Resume) == 0 {
		return nil, fmt.Errorf("%s cannot resume a conversation in its terminal interface; it would start a new one", a.Name)
	}
	if !resume && len(a.TUI.New) > 0 {
		conv = newUUID()
	}
	if worktree.IsRepo(meta.Dir) {
		if cp, created, err := worktree.Snapshot(meta.Dir, id, "before terminal mode"); err == nil && created && s != nil {
			s.publish(EventCheckpoint, cp)
		}
	}
	gateway := gatewayFor(m.opts.Gateway, meta)
	info := TermInfo{Session: id, Name: TermAgent, Kind: TermAgent, Command: a.TUI.Command, Args: tuiArgs(a.TUI, meta, conv, resume, gateway),
		Dir: meta.Dir, Cols: cols, Rows: rows}
	info.Args = m.termFacts(info.Args, meta, gateway, a.routed(meta.Model).envMap(id, gateway, a.TUI.Env))
	if resume {
		info.Resumed = conv
	}
	if s != nil {
		s.publish(EventTerminal, map[string]any{"view": ViewTerminal, "terminal": info})
		s.stop() // the agent lets go of its conversation before the interface takes it
	}
	extra := a.env(id, gateway, a.TUI.Env)
	given := map[string]string{}
	for _, kv := range extra {
		k, v, _ := strings.Cut(kv, "=")
		given[k] = v
	}
	m.claudeUnsigned(a, gateway, given)
	noProxy := proxyEnv(given, gateway)
	extra = envList(given)
	tenv := withoutVars(termEnv(extra, id), append(inheritedUnset(m.opts.Gateway, gateway, meta.Agent, given), noProxy...))
	t, started, err := m.startTerm(info, tenv, func(t *Term, killed bool) {
		// Back where it was: an agent that was running over ACP restarts
		// there when its interface exits on its own.
		m.leftTerminal(id, wasLive && !killed)
	})
	if err != nil {
		if wasLive {
			_, _ = m.Resume(context.Background(), id)
		}
		return nil, err
	}
	if !started {
		return t, nil
	}
	saved, err := m.store.Load(id)
	if err != nil {
		saved = meta
	}
	saved.View, saved.Status, saved.Error, saved.Updated = ViewTerminal, StatusTerminal, "", time.Now().UTC()
	if conv != "" {
		saved.ACPSession = conv
	}
	_ = m.store.Save(saved)
	m.terminalMode(saved, conv, true)
	return t, nil
}

// leftTerminal records that a session's agent interface exited, and
// restarts the agent over ACP when asked.
func (m *Manager) leftTerminal(id string, resume bool) {
	meta, err := m.store.Load(id)
	if err != nil {
		return
	}
	if worktree.IsRepo(meta.Dir) {
		_, _, _ = worktree.Snapshot(meta.Dir, id, "after terminal mode")
	}
	meta.View, meta.Updated = "", time.Now().UTC()
	// Claude Code's own interface asked which account to go on with, if
	// it had to: the conversation goes on with the sign-in there is now.
	m.adoptSignIn(&meta)
	if meta.Status == StatusTerminal {
		meta.Status = StatusExited
	}
	_ = m.store.Save(meta)
	m.terminalMode(meta, meta.ACPSession, false)
	if resume {
		go func() {
			if _, err := m.Resume(context.Background(), id); err != nil {
				m.log.Warn("back to conversation mode failed", "session", id, "err", err)
				return
			}
			m.Publish(id, EventTerminal, map[string]string{"view": ViewConversation})
		}()
	}
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
