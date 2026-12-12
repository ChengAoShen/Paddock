//go:build unix

package agentd

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
)

// termManager is a Manager whose shell is the fake interface and whose
// "fake" agent has a terminal interface (the fake one too).
func termManager(t *testing.T) (*Manager, *Remote) {
	t.Helper()
	reg := &Registry{agents: map[string]Agent{}}
	env := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	reg.Add(Agent{ID: "fake", Name: "Fake", Command: acptest.Command(), Args: acptest.Args(), Env: env,
		TUI: &TUI{Command: os.Args[0], Args: []string{"-test.run=^$"}, Resume: []string{"--resume", "{session}"}, New: []string{"--session-id", "{session}"},
			Env: map[string]string{fakeTUIEnv: "1", acptestEnvKey(): ""}}})
	m, err := New(Options{Home: t.TempDir(), Registry: reg, Shell: "/usr/bin/env", ShellArgs: []string{fakeTUIEnv + "=1", os.Args[0], "-test.run=^$"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	srv := httptest.NewServer(m.Handler())
	t.Cleanup(srv.Close)
	return m, &Remote{Base: srv.URL, HTTP: srv.Client()}
}

// acptestEnvKey is the fake ACP agent's marker, cleared for interfaces
// started with the agent's environment.
func acptestEnvKey() string {
	k, _, _ := strings.Cut(acptest.Env()[0], "=")
	return k
}

// reader collects a TermConn's output.
type reader struct {
	mu   sync.Mutex
	buf  strings.Builder
	done chan struct{}
}

func readAll(tc *TermConn) *reader {
	r := &reader{done: make(chan struct{})}
	go func() {
		defer close(r.done)
		b := make([]byte, 4096)
		for {
			n, err := tc.Read(b)
			r.mu.Lock()
			r.buf.Write(b[:n])
			r.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return r
}

func (r *reader) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

func (r *reader) wait(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(r.String(), want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %q in output:\n%s", want, r.String())
}

// TestTerminalShell: a shell terminal in the session's directory with
// several viewers: the size a viewer brings reaches the program (which
// sees SIGWINCH), input from one is seen by all, a read-only viewer can
// neither type nor resize, a viewer attaching later replays the
// scrollback, detaching leaves the program running, and its exit reaches
// every viewer.
func TestTerminalShell(t *testing.T) {
	m, api := termManager(t)
	ctx := context.Background()
	dir := t.TempDir()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	info, err := m.StartTerminal(ctx, meta.ID, TermRequest{Kind: TermShell, Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "shell" || !info.Running || info.Dir != dir || info.PID == 0 {
		t.Fatalf("info %+v", info)
	}

	waitOutput(t, m.term(meta.ID, "shell"), "FAKETUI")
	v1, err := DialTerminal(ctx, api, TermOpen{Session: meta.ID, Name: "shell", Cols: 120, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	r1 := readAll(v1)
	r1.wait(t, "FAKETUI args= size=100x30") // replayed from before the viewer came
	r1.wait(t, "size=120x40")               // the viewer's size, through SIGWINCH

	v2, err := DialTerminal(ctx, api, TermOpen{Session: meta.ID, Name: "shell", Readonly: true, Cols: 10, Rows: 5})
	if err != nil {
		t.Fatal(err)
	}
	if !v2.Readonly() || v2.Info().Cols != 120 {
		t.Fatalf("read-only viewer: readonly=%v info %+v", v2.Readonly(), v2.Info())
	}
	var resized sync.WaitGroup
	resized.Add(1)
	var once sync.Once
	v2.OnResize(func(c, r int) {
		if c == 90 && r == 20 {
			once.Do(resized.Done)
		}
	})
	r2 := readAll(v2)
	r2.wait(t, "size=120x40") // scrollback replay
	if _, err := v1.Write([]byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	r1.wait(t, "got:hello")
	r2.wait(t, "got:hello")
	v2.Write([]byte("nope\n"))
	time.Sleep(100 * time.Millisecond)
	v1.Write([]byte("after\n"))
	r1.wait(t, "got:after")
	if strings.Contains(r1.String(), "got:nope") {
		t.Fatal("a read-only viewer typed")
	}

	// Detach: the program keeps running; a new viewer replays it all.
	v1.Close()
	<-r1.done
	if !m.term(meta.ID, "shell").Running() {
		t.Fatal("detaching stopped the terminal")
	}
	v3, err := DialTerminal(ctx, api, TermOpen{Session: meta.ID, Name: "shell", Cols: 90, Rows: 20, NoCreate: true})
	if err != nil {
		t.Fatal(err)
	}
	r3 := readAll(v3)
	r3.wait(t, "got:after")
	r3.wait(t, "size=90x20")
	waitGroup(t, &resized, "read-only viewer told of the resize")
	if list, _ := m.Terminals(ctx, meta.ID); len(list) != 1 || list[0].Viewers != 2 || list[0].Cols != 90 {
		t.Fatalf("terminals %+v", list)
	}

	v3.Write([]byte("exit\n"))
	<-r3.done
	<-r2.done
	if code, ok := v3.ExitCode(); !ok || code != 3 {
		t.Fatalf("exit code %d %v", code, ok)
	}
	if code, ok := v2.ExitCode(); !ok || code != 3 {
		t.Fatalf("read-only viewer exit code %d %v", code, ok)
	}
	list, _ := m.Terminals(ctx, meta.ID)
	if len(list) != 1 || list[0].Running || list[0].ExitCode == nil || *list[0].ExitCode != 3 {
		t.Fatalf("finished terminal %+v", list)
	}
	// A finished terminal still shows what it printed; attaching anew
	// (not read-only) starts another.
	v4, err := DialTerminal(ctx, api, TermOpen{Session: meta.ID, Name: "shell", Readonly: true})
	if err != nil {
		t.Fatal(err)
	}
	r4 := readAll(v4)
	<-r4.done
	if !strings.Contains(r4.String(), "got:after") {
		t.Fatalf("finished terminal replay: %q", r4.String())
	}
	if err := m.KillTerminal(ctx, meta.ID, "shell"); err != nil {
		t.Fatal(err)
	}
	if _, err := DialTerminal(ctx, api, TermOpen{Session: meta.ID, Name: "shell-2", NoCreate: true}); err == nil || !strings.Contains(err.Error(), "no terminal") {
		t.Fatalf("attach to a missing terminal: %v", err)
	}
}

func waitOutput(t *testing.T, tm *Term, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		tm.mu.Lock()
		ok := strings.Contains(string(tm.buf), want)
		tm.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("terminal never printed %q", want)
}

func waitGroup(t *testing.T, wg *sync.WaitGroup, what string) {
	t.Helper()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out: %s", what)
	}
}

// TestTerminalMode switches a session from conversation mode (ACP) to
// terminal mode (the agent's interface resuming its conversation) and
// back (session/load), by request and when the interface exits.
func TestTerminalMode(t *testing.T) {
	m, api := termManager(t)
	ctx := context.Background()
	dir := gitRepo(t)
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: dir, Prompt: &PromptRequest{Text: "hello there"}})
	if err != nil {
		t.Fatal(err)
	}
	waitEvent(t, m, meta.ID, 0, EventTurnEnd)
	meta = waitStatus(t, m, meta.ID, StatusIdle)
	conv := meta.ACPSession
	if conv == "" {
		t.Fatal("no ACP session")
	}

	since := lastSeq(t, m, meta.ID)
	got, err := m.SetView(ctx, meta.ID, ViewRequest{View: ViewTerminal, Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusTerminal || got.View != ViewTerminal || got.ACPSession != conv {
		t.Fatalf("terminal mode meta %+v", got)
	}
	if m.get(meta.ID) != nil {
		t.Fatal("the ACP agent still runs in terminal mode")
	}
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "x"}); err == nil || !strings.Contains(err.Error(), "terminal mode") {
		t.Fatalf("prompt in terminal mode: %v", err)
	}
	evs, _ := m.store.ReadEvents(meta.ID, since)
	sawTerm := false
	for _, e := range evs {
		if e.Kind == EventTerminal {
			var d struct {
				View     string   `json:"view"`
				Terminal TermInfo `json:"terminal"`
			}
			json.Unmarshal(e.Data, &d)
			sawTerm = d.View == ViewTerminal && d.Terminal.Resumed == conv
		}
	}
	if !sawTerm {
		t.Fatalf("no terminal event: %+v", evs)
	}
	tc, err := DialTerminal(ctx, api, TermOpen{Session: meta.ID}) // "agent" by default
	if err != nil {
		t.Fatal(err)
	}
	r := readAll(tc)
	r.wait(t, "FAKETUI args=--resume "+conv+" size=100x30")
	if info := tc.Info(); info.Kind != TermAgent || info.Resumed != conv {
		t.Fatalf("agent terminal %+v", info)
	}
	// Starting it again returns the running one.
	if info, err := m.StartTerminal(ctx, meta.ID, TermRequest{}); err != nil || info.PID != tc.Info().PID {
		t.Fatalf("second start: %+v %v", info, err)
	}

	// Back to conversation mode: the interface is closed, the agent
	// reloads the same ACP session.
	since = lastSeq(t, m, meta.ID)
	if _, err := m.SetView(ctx, meta.ID, ViewRequest{View: ViewConversation}); err != nil {
		t.Fatal(err)
	}
	<-r.done
	ready := waitEvent(t, m, meta.ID, since, EventReady)
	var rd struct {
		ACPSession string `json:"acp_session"`
	}
	json.Unmarshal(ready.Data, &rd)
	if rd.ACPSession != conv {
		t.Fatalf("reloaded %q, want %q", rd.ACPSession, conv)
	}
	got = waitStatus(t, m, meta.ID, StatusIdle)
	if got.View != "" {
		t.Fatalf("view after switching back: %+v", got)
	}
	cps, _ := m.Checkpoints(meta.ID)
	if len(cps) == 0 {
		t.Fatal("no checkpoints")
	}

	// The interface exiting on its own also brings the agent back.
	if _, err := m.SetView(ctx, meta.ID, ViewRequest{View: ViewTerminal}); err != nil {
		t.Fatal(err)
	}
	tc, err = DialTerminal(ctx, api, TermOpen{Session: meta.ID, NoCreate: true})
	if err != nil {
		t.Fatal(err)
	}
	r = readAll(tc)
	r.wait(t, "FAKETUI")
	since = lastSeq(t, m, meta.ID)
	tc.Write([]byte("exit\n"))
	<-r.done
	waitEvent(t, m, meta.ID, since, EventReady)
	waitStatus(t, m, meta.ID, StatusIdle)
	since = lastSeq(t, m, meta.ID)
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, m, meta.ID, since, EventTurnEnd)
	waitStatus(t, m, meta.ID, StatusIdle)

	// Killing the interface instead leaves the agent stopped.
	if _, err := m.SetView(ctx, meta.ID, ViewRequest{View: ViewTerminal}); err != nil {
		t.Fatal(err)
	}
	if err := m.KillTerminal(ctx, meta.ID, TermAgent); err != nil {
		t.Fatal(err)
	}
	if got := waitStatus(t, m, meta.ID, StatusExited); got.View != "" {
		t.Fatalf("after kill: %+v", got)
	}
}

func TestTUIArgs(t *testing.T) {
	tui := &TUI{Command: "claude", Args: []string{"--x"}, Resume: []string{"--resume", "{session}"}, New: []string{"--session-id", "{session}"},
		Model: []string{"--model", "{model}"}, Gateway: []string{"-c", "u={gateway}/v1"}}
	got := strings.Join(tuiArgs(tui, Meta{Model: "opus"}, "abc", true, "http://gw"), " ")
	if got != "--x --resume abc --model opus -c u=http://gw/v1" {
		t.Fatalf("resume args: %s", got)
	}
	got = strings.Join(tuiArgs(tui, Meta{Model: "default"}, "n1", false, ""), " ")
	if got != "--x --session-id n1" {
		t.Fatalf("new args: %s", got)
	}
	// Codex's interface names the Paddock session in its base URL.
	codex := Builtins()[1]
	got = strings.Join(tuiArgs(codex.TUI, Meta{ID: "s9"}, "t1", true, "http://gw"), " ")
	if !strings.Contains(got, `openai_base_url="http://gw/s/s9/v1"`) {
		t.Fatalf("codex args: %s", got)
	}
	if u := newUUID(); len(u) != 36 || u[14] != '4' {
		t.Fatalf("uuid %s", u)
	}
}

func TestTermScrollbackTrim(t *testing.T) {
	tm := &Term{max: 64, viewers: map[*termViewer]struct{}{}, exited: make(chan struct{})}
	for i := 0; i < 20; i++ {
		tm.output([]byte("line of output\n"))
	}
	if len(tm.buf) > 64 || !tm.trimmed {
		t.Fatalf("buffer %d trimmed=%v", len(tm.buf), tm.trimmed)
	}
	_, replay := tm.attach(true)
	if !strings.HasPrefix(string(replay), "line of output\n") {
		t.Fatalf("replay starts mid-line: %q", replay)
	}
}

func TestConcurrentSameNameTerminal(t *testing.T) {
	m, _ := termManager(t)
	info := TermInfo{Session: MachineTerm, Name: "duplicate", Kind: TermShell,
		Command: m.opts.Shell, Args: m.opts.ShellArgs, Dir: t.TempDir(), Cols: 80, Rows: 24}
	type result struct {
		term    *Term
		started bool
		err     error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	duplicateExited := make(chan struct{}, 2)
	for range 2 {
		go func() {
			<-start
			term, started, err := m.startTerm(info, termEnv(nil, ""), func(_ *Term, _ bool) {
				duplicateExited <- struct{}{}
			})
			results <- result{term, started, err}
		}()
	}
	close(start)
	a, b := <-results, <-results
	for _, r := range []result{a, b} {
		if r.term != nil {
			t.Cleanup(r.term.Kill)
		}
		if r.err != nil {
			t.Error(r.err)
		}
	}
	if a.err != nil || b.err != nil {
		t.FailNow()
	}
	if a.term != b.term || a.started == b.started || m.term(info.Session, info.Name) != a.term || !a.term.Running() {
		t.Fatalf("same-name starts did not share a running terminal: %+v %+v", a, b)
	}
	select {
	case <-duplicateExited:
		t.Fatal("an unregistered terminal ran its exit callback")
	default:
	}
}
