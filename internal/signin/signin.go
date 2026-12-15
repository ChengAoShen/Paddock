// Package signin adds a subscription account from Paddock itself: the
// vendor's page opens in the browser and Paddock finishes on its own,
// keeping the sign-in in a home of its own under <Paddock home>/accounts/
// <kind>/, which the gateway then adds to its pool.
//
//   - codex: ChatGPT's OAuth with PKCE, as `codex login` does it;
//   - claude: Claude Code's own `claude auth login`, run in the background;
//   - copilot: GitHub's device code, as Copilot's editors sign in;
//   - a program of providers.ProgramHomes (home-kimi, grok…): its own
//     login command, in a terminal, in the new home (terminal.go).
//
// Ported from yetone/magpie (MIT): internal/provider/signin.go,
// claude_signin.go and copilot_signin.go.
package signin

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"paddock/internal/providers"
)

// Timeout is how long a sign-in waits for the user; a var for tests.
var Timeout = 10 * time.Minute

// State is where a sign-in stands, as GET /paddock/signin/{id} answers.
type State struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	URL  string `json:"url"`            // the vendor's page, to open or copy
	Code string `json:"code,omitempty"` // to type there (Copilot's device code)
	// State is waiting, done, failed or canceled.
	State   string `json:"state"`
	Message string `json:"message,omitempty"` // why it failed, or a note once done
	User    string `json:"user,omitempty"`    // the account, once done
	// Paste: a code or callback address pasted finishes it.
	Paste bool `json:"paste,omitempty"`
	// Restart: signed in, but Paddock must restart to use it.
	Restart bool `json:"restart,omitempty"`
	// Again: the account was in the pool already.
	Again bool `json:"again,omitempty"`
	// Terminal: the program signs in with its own login command, run in a
	// terminal (Login, with Var set to Home); Slash is what to type in it
	// when it opens the program's own interface (terminal.go).
	Terminal bool     `json:"terminal,omitempty"`
	Program  string   `json:"program,omitempty"`
	Login    []string `json:"login,omitempty"`
	Slash    string   `json:"slash,omitempty"`
	Var      string   `json:"var,omitempty"`
	Home     string   `json:"home,omitempty"`
}

// Added is what the pool made of a new home: added, the account joined;
// restart, no provider of its kind runs yet.
type Added func(kind, home string) (added, restart bool)

// Manager runs the sign-ins.
type Manager struct {
	// Home is Paddock's home, under which accounts/<kind>/ is made.
	Home func() string
	// Added hands a signed-in home to the pool.
	Added Added

	mu    sync.Mutex
	flows map[string]*flow
}

// Kinds are the subscriptions Paddock signs in to.
var Kinds = []string{"codex", "claude", "copilot"}

type flow struct {
	m    *Manager
	mu   sync.Mutex
	st   State
	home string // the account's home being made
	done chan struct{}
	end  time.Time

	finished bool // an outcome is being recorded
	kept     bool // the sign-in is written: too late to cancel
	stop     func()

	// codex
	verifier, state, redirect string
	srv                       *http.Server
	claimed                   bool

	// claude
	claude *claudeRun
}

func token(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Start begins signing in to an account of kind.
func (m *Manager) Start(kind string) (State, error) {
	var begin func(*flow) error
	switch kind {
	case "codex":
		begin = (*flow).beginCodex
	case "claude":
		begin = (*flow).beginClaude
	case "copilot":
		begin = (*flow).beginCopilot
	default:
		if providers.ProgramHomeKind(kind) == nil {
			return State{}, fmt.Errorf("Paddock can't sign in to %q accounts", kind)
		}
		begin = (*flow).beginTerminal
	}
	home, err := m.newHome(kind)
	if err != nil {
		return State{}, err
	}
	f := &flow{m: m, home: home, done: make(chan struct{}), verifier: token(48), state: token(24)}
	f.st = State{ID: token(9), Kind: kind, State: "waiting"}

	// one sign-in per kind at a time: a newer one replaces the older
	// (Codex's callback port can't be shared)
	m.mu.Lock()
	if m.flows == nil {
		m.flows = map[string]*flow{}
	}
	var old []*flow
	for id, o := range m.flows {
		if o.st.Kind == kind || !o.end.IsZero() && time.Since(o.end) > Timeout {
			old = append(old, o)
			delete(m.flows, id)
		}
	}
	m.mu.Unlock()
	for _, o := range old {
		o.finish(State{State: "canceled"})
	}

	if err := begin(f); err != nil {
		f.finish(State{State: "failed", Message: err.Error()})
		return State{}, err
	}
	m.mu.Lock()
	m.flows[f.st.ID] = f
	m.mu.Unlock()
	go func() {
		select {
		case <-f.done:
		case <-time.After(Timeout):
			f.finish(State{State: "failed", Message: "The sign-in timed out. Start it again."})
		}
	}()
	return f.status(), nil
}

// newHome makes <home>/accounts/<kind>/<UTC time>, one of its own.
func (m *Manager) newHome(kind string) (string, error) {
	root := filepath.Join(m.Home(), "accounts", kind)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	name := time.Now().UTC().Format("20060102-150405")
	for i := 1; ; i++ {
		dir := filepath.Join(root, name)
		if i > 1 {
			dir += fmt.Sprintf("-%d", i)
		}
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			return dir, nil
		}
		if !os.IsExist(err) || i > 100 {
			return "", err
		}
	}
}

func (m *Manager) get(id string) (*flow, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.flows[id]
	return f, ok
}

// Status is where sign-in id stands.
func (m *Manager) Status(id string) (State, bool) {
	f, ok := m.get(id)
	if !ok {
		return State{}, false
	}
	return f.status(), true
}

// Cancel stops sign-in id.
func (m *Manager) Cancel(id string) {
	if f, ok := m.get(id); ok {
		f.finish(State{State: "canceled"})
	}
}

// Paste finishes sign-in id with what its page left: the code it shows,
// or the address a browser that couldn't come back ended on.
func (m *Manager) Paste(id, text string) error {
	f, ok := m.get(id)
	if !ok {
		return errors.New("no such sign-in")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("paste the code or the address first")
	}
	st := f.status()
	if st.State != "waiting" {
		return errors.New("this sign-in is over; start it again")
	}
	switch st.Kind {
	case "codex":
		return f.pasteCodex(text)
	case "claude":
		return f.pasteClaude(text)
	}
	return errors.New("this sign-in finishes on its own")
}

// Wait blocks until sign-in id is over, or d passes.
func (m *Manager) Wait(id string, d time.Duration) (State, bool) {
	f, ok := m.get(id)
	if !ok {
		return State{}, false
	}
	select {
	case <-f.done:
	case <-time.After(d):
	}
	return f.status(), true
}

func (f *flow) status() State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st
}

var errOver = errors.New("the sign-in was canceled; start it again")

// keep writes the sign-in (write) unless the sign-in is over: a cancel
// either comes first and nothing is written, or comes too late.
func (f *flow) keep(write func() error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.finished {
		return errOver
	}
	if err := write(); err != nil {
		return err
	}
	f.kept = true
	return nil
}

// signedIn finishes a sign-in whose home now holds the account user:
// the pool takes it, then the sign-in reads done.
func (f *flow) signedIn(user string) {
	f.mu.Lock()
	if f.finished {
		f.mu.Unlock()
		return
	}
	f.finished, f.kept = true, true
	kind, home := f.st.Kind, f.home
	f.mu.Unlock()
	out := State{State: "done", User: user}
	added, restart := false, true
	if f.m.Added != nil {
		added, restart = f.m.Added(kind, home)
	}
	switch {
	case restart:
		out.Restart = true
	case !added:
		// already in the pool: this second home of it goes
		out.Again = true
		_ = os.RemoveAll(home)
	}
	f.record(out)
}

// finish ends a sign-in that didn't get an account: its home goes.
func (f *flow) finish(out State) {
	f.mu.Lock()
	if f.finished || f.kept {
		f.mu.Unlock()
		return
	}
	f.finished = true
	stop := f.stop
	f.stop = nil
	f.mu.Unlock()
	if stop != nil {
		stop()
	}
	_ = os.RemoveAll(f.home)
	f.record(out)
}

func (f *flow) record(out State) {
	f.mu.Lock()
	out.ID, out.Kind, out.URL, out.Code, out.Paste = f.st.ID, f.st.Kind, f.st.URL, f.st.Code, f.st.Paste
	out.Terminal, out.Program, out.Login, out.Slash, out.Var, out.Home = f.st.Terminal, f.st.Program, f.st.Login, f.st.Slash, f.st.Var, f.st.Home
	f.st, f.end = out, time.Now()
	stop, srv := f.stop, f.srv
	f.mu.Unlock()
	close(f.done)
	if stop != nil {
		stop()
	}
	if srv != nil {
		go func() {
			time.Sleep(time.Second) // after the browser has had its page
			_ = srv.Close()
		}()
	}
}

// Routes serves the sign-ins:
//
//	POST   /paddock/signin             {"kind"}  -> State
//	GET    /paddock/signin/{id}                  -> State
//	POST   /paddock/signin/{id}/paste  {"text"}  -> State
//	DELETE /paddock/signin/{id}
func (m *Manager) Routes(mux *http.ServeMux) {
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("POST /paddock/signin", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Kind string `json:"kind"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		st, err := m.Start(req.Kind)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		reply(w, st)
	})
	mux.HandleFunc("GET /paddock/signin/{id}", func(w http.ResponseWriter, r *http.Request) {
		st, ok := m.Status(r.PathValue("id"))
		if !ok {
			http.Error(w, "no such sign-in", http.StatusNotFound)
			return
		}
		reply(w, st)
	})
	mux.HandleFunc("POST /paddock/signin/{id}/paste", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		id := r.PathValue("id")
		if err := m.Paste(id, req.Text); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		st, _ := m.Status(id)
		reply(w, st)
	})
	mux.HandleFunc("DELETE /paddock/signin/{id}", func(w http.ResponseWriter, r *http.Request) {
		m.Cancel(r.PathValue("id"))
		reply(w, map[string]bool{"ok": true})
	})
}

// page is what the browser shows at the end of a sign-in.
func page(w http.ResponseWriter, ok bool, title, msg string) {
	status := http.StatusOK
	if !ok {
		status = http.StatusBadRequest
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Paddock</title>
<body style="font:15px -apple-system,system-ui,sans-serif;display:grid;place-items:center;height:90vh;margin:0;color:#222">
<div style="text-align:center"><h2 style="margin:0 0 8px">%s</h2><p style="color:#666;margin:0">%s</p></div>`,
		htmlEscape(title), htmlEscape(msg))
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}
