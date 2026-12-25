package agentd

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) {
	if acptest.IsAgent() {
		acptest.Main()
		return
	}
	if os.Getenv(fakeTUIEnv) == "1" {
		fakeTUI()
		return
	}
	if root := os.Getenv(writerProcEnv); root != "" { // loglock_test.go
		os.Exit(writeFromAnotherProcess(root))
	}
	os.Exit(hometest.Run(m))
}

// fakeEnv is the environment that makes the test binary the fake agent.
func fakeEnv() map[string]string {
	env := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	return env
}

// fakeAgent is the fake agent under id and name.
func fakeAgent(id, name string) Agent {
	return Agent{ID: id, Name: name, Command: acptest.Command(), Args: acptest.Args(), Env: fakeEnv()}
}

// managerWith is a Manager on opts with agents in its registry (a temp
// home unless opts has one), closed with the test.
func managerWith(t *testing.T, opts Options, agents ...Agent) *Manager {
	t.Helper()
	reg := &Registry{agents: map[string]Agent{}}
	for _, a := range agents {
		reg.Add(a)
	}
	if opts.Home == "" {
		opts.Home = t.TempDir()
	}
	opts.Registry = reg
	m, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

func newManager(t *testing.T) *Manager {
	t.Helper()
	a := fakeAgent("fake", "Fake")
	a.Icon = "fake"
	return managerWith(t, Options{}, a)
}

// create makes a session and subscribes to its events from the start
// (until the test ends).
func create(t *testing.T, m *Manager, req CreateRequest) (Meta, <-chan Event) {
	t.Helper()
	meta, err := m.Create(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	return meta, ch
}

func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

// until reads events until one satisfies stop, answering permission
// requests with decision. It returns the agent's message text.
func until(t *testing.T, b Backend, ch <-chan Event, decision string, stop func(Event) bool) string {
	t.Helper()
	var text strings.Builder
	timeout := time.After(15 * time.Second)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				t.Fatalf("event stream ended; text so far: %s", text.String())
			}
			switch e.Kind {
			case EventUpdate:
				var n acp.SessionNotification
				_ = json.Unmarshal(e.Data, &n)
				if n.Update.Kind == acp.UpdateAgentMessage && n.Update.Content != nil {
					text.WriteString(n.Update.Content.Text)
				}
			case EventPermission:
				var a Approval
				_ = json.Unmarshal(e.Data, &a)
				if decision != "" {
					if err := b.Answer(context.Background(), a.ID, decision); err != nil {
						t.Fatal(err)
					}
				}
			case EventError:
				t.Logf("error event: %s", e.Data)
			}
			if stop(e) {
				return text.String()
			}
		case <-timeout:
			t.Fatalf("timed out; text so far: %s", text.String())
		}
	}
}

func isKind(k string) func(Event) bool { return func(e Event) bool { return e.Kind == k } }

func TestSessionWorktreeApprovalsCheckpoints(t *testing.T) {
	m := newManager(t)
	repo := gitRepo(t)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: repo, Worktree: true, Model: "fake-large",
		Prompt: &PromptRequest{Text: "work now"}})
	if err != nil {
		t.Fatal(err)
	}
	if meta.Branch != "paddock/work-now-"+meta.ID[:6] || filepath.Base(meta.Worktree) != meta.ID || !strings.Contains(meta.Dir, ".paddock") {
		t.Fatalf("meta %+v", meta)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	text := until(t, m, ch, "always", isKind(EventTurnEnd))
	for _, want := range []string{"permission: always", "read: there", "terminal: exit=3"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q: %s", want, text)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(meta.Dir, "hello.txt")); string(b) != "hi\nthere\n" {
		t.Errorf("hello.txt in worktree = %q", b)
	}
	if _, err := os.Stat(filepath.Join(repo, "hello.txt")); err == nil {
		t.Error("main checkout touched")
	}

	// Second turn: checkpoint 2 holds hello.txt.
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	if text := until(t, m, ch, "", isKind(EventTurnEnd)); text != "echo: hello" {
		t.Errorf("echo %q", text)
	}
	cps, err := m.Checkpoints(meta.ID)
	if err != nil || len(cps) != 2 {
		t.Fatalf("checkpoints %+v %v", cps, err)
	}
	diff, err := m.Diff(meta.ID, 1)
	if err != nil || !strings.Contains(diff, "+there") {
		t.Errorf("diff %q %v", diff, err)
	}
	if _, err := m.Restore(meta.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(meta.Dir, "hello.txt")); err == nil {
		t.Error("restore kept hello.txt")
	}

	// The log on disk has everything, in order, and the model was set.
	evs, _ := m.store.ReadEvents(meta.ID, 0)
	kinds := map[string]int{}
	status := ""
	for i, e := range evs {
		kinds[e.Kind]++
		// A turn shows as working before its checkpoint is taken.
		if e.Kind == EventStatus {
			var st struct{ Status string }
			_ = json.Unmarshal(e.Data, &st)
			status = st.Status
		}
		if e.Kind == EventCheckpoint && strings.Contains(string(e.Data), `"commit"`) && !strings.Contains(string(e.Data), `"restored"`) && status != StatusRunning {
			t.Errorf("checkpoint taken while %q, before the turn showed as working: %s", status, e.Data)
		}
		if e.Seq != int64(i+1) {
			t.Fatalf("seq %d at %d", e.Seq, i)
		}
		if e.Kind == EventReady && !strings.Contains(string(e.Data), `"model":"fake-large"`) {
			t.Errorf("ready %s", e.Data)
		}
		// A turn's end carries the tokens the agent told.
		if e.Kind == EventTurnEnd && !strings.Contains(string(e.Data), `"inputTokens":20`) {
			t.Errorf("turn_end %s", e.Data)
		}
	}
	for _, k := range []string{EventSession, EventReady, EventPrompt, EventUpdate, EventPermission, EventResolved, EventTurnEnd, EventCheckpoint} {
		if kinds[k] == 0 {
			t.Errorf("no %s event in log (%v)", k, kinds)
		}
	}
	// The terminal the agent ran left its output and its exit in the log.
	var term strings.Builder
	var exit *acp.ExitStatus
	for _, e := range evs {
		var o TermOutput
		if e.Kind == EventTermOutput && json.Unmarshal(e.Data, &o) == nil && o.Terminal != "" {
			term.WriteString(o.Output)
			if o.Exit != nil {
				exit = o.Exit
			}
		}
	}
	if out := term.String(); !strings.Contains(out, "out") || !strings.Contains(out, "err") || exit == nil || exit.ExitCode == nil || *exit.ExitCode != 3 {
		t.Errorf("terminal output %q, exit %+v", out, exit)
	}
}

// The images an agent shows, in a message or a tool's result, are kept
// as attachments under the hash of their bytes.
func TestAgentImagesKept(t *testing.T) {
	m := newManager(t)
	_, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &PromptRequest{Text: "draw it"}})
	until(t, m, ch, "", isKind(EventTurnEnd))
	for _, want := range []string{"hi", "yo"} {
		sum := sha256.Sum256([]byte(want))
		a, b, err := m.Attachment(hex.EncodeToString(sum[:]))
		if err != nil || string(b) != want || a.Mime != "image/png" {
			t.Errorf("image %q: %+v %q %v", want, a, b, err)
		}
	}
}

func TestAPIImagesStopResume(t *testing.T) {
	m := newManager(t)
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	r := &Remote{Base: srv.URL, HTTP: srv.Client()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel() // ends the event streams before srv.Close waits for them
	if !r.Ping(ctx) {
		t.Fatal("ping")
	}
	meta, err := r.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := r.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	png := []byte("\x89PNG\r\n\x1a\n0000")
	if err := r.Prompt(ctx, meta.ID, PromptRequest{Text: "see", Images: []ImageInput{{Data: base64.StdEncoding.EncodeToString(png), MimeType: "image/png"}}}); err != nil {
		t.Fatal(err)
	}
	if text := until(t, r, ch, "", isKind(EventTurnEnd)); text != "echo: see images=image/png" {
		t.Errorf("echo %q", text)
	}
	// The image is stored once by hash and listed in the prompt record.
	files, _ := filepath.Glob(filepath.Join(m.opts.Home, "attachments", "*.png"))
	if len(files) != 1 {
		t.Errorf("attachments %v", files)
	}

	// A pending approval is visible to any client and answerable over HTTP.
	if err := r.Prompt(ctx, meta.ID, PromptRequest{Text: "work"}); err != nil {
		t.Fatal(err)
	}
	until(t, r, ch, "", isKind(EventPermission))
	var pending []Approval
	if err := r.do(ctx, "GET", "/v1/approvals", nil, &pending); err != nil || len(pending) != 1 {
		t.Fatalf("approvals %+v %v", pending, err)
	}
	if err := r.Answer(ctx, pending[0].ID, "reject"); err != nil {
		t.Fatal(err)
	}
	if text := until(t, r, ch, "", isKind(EventTurnEnd)); !strings.Contains(text, "selected no") {
		t.Errorf("reject: %q", text)
	}

	if err := r.Stop(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	list, _ := r.Sessions(ctx)
	if len(list) != 1 || list[0].Status != StatusStopped || list[0].Turns != 2 {
		t.Fatalf("sessions %+v", list)
	}
	if err := r.Prompt(ctx, meta.ID, PromptRequest{Text: "x"}); err == nil {
		t.Error("prompt to stopped session accepted")
	}

	// Resume reloads the agent session without re-logging its replay.
	before, _ := m.store.ReadEvents(meta.ID, 0)
	if err := r.do(ctx, "POST", "/v1/sessions/"+meta.ID+"/resume", struct{}{}, nil); err != nil {
		t.Fatal(err)
	}
	ch, _ = r.Events(ctx, meta.ID, before[len(before)-1].Seq)
	until(t, r, ch, "", isKind(EventReady))
	if err := r.Prompt(ctx, meta.ID, PromptRequest{Text: "again"}); err != nil {
		t.Fatal(err)
	}
	if text := until(t, r, ch, "", isKind(EventTurnEnd)); text != "echo: again" {
		t.Errorf("after resume %q", text)
	}
	evs, _ := m.store.ReadEvents(meta.ID, 0)
	for _, e := range evs {
		if e.Kind == EventUpdate && strings.Contains(string(e.Data), "earlier prompt") {
			t.Error("replayed history logged twice")
		}
	}

	// Browser origins are refused.
	req, _ := http.NewRequest("GET", srv.URL+"/v1/sessions", nil)
	req.Header.Set("Origin", "https://evil.example")
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("foreign origin got %d", res.StatusCode)
	}
}

func TestCancelPendingApproval(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Prompt: &PromptRequest{Text: "wait"}})
	until(t, m, ch, "", isKind(EventPermission))
	if len(m.Approvals()) != 1 {
		t.Fatal("approval not queued")
	}
	if err := m.Cancel(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	var end Event
	until(t, m, ch, "", func(e Event) bool { end = e; return e.Kind == EventTurnEnd })
	if !strings.Contains(string(end.Data), acp.StopCancelled) {
		t.Errorf("turn end %s", end.Data)
	}
	if len(m.Approvals()) != 0 {
		t.Error("approval left pending")
	}
}

func TestAutoApproveAndUnknownAgent(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	if _, err := m.Create(ctx, CreateRequest{Agent: "nope", Dir: t.TempDir()}); err == nil {
		t.Error("unknown agent accepted")
	}
	_, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), AutoApprove: true, Prompt: &PromptRequest{Text: "work"}})
	if text := until(t, m, ch, "", isKind(EventTurnEnd)); !strings.Contains(text, "permission: yes") {
		t.Errorf("auto approve: %q", text)
	}
}

func TestRegistry(t *testing.T) {
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "agents.json"), []byte(`[{"id":"codex","env":{"X":"1"}},{"id":"mine","name":"Mine","command":"mine-acp","icon":"deepseek"}]`), 0o644)
	r, err := LoadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := r.Get("codex")
	if c.Command != "codex" || c.Native != "codex" || c.Env["X"] != "1" {
		t.Errorf("codex %+v", c)
	}
	if a, ok := r.Get("antigravity"); !ok || a.Command != "agy" || a.Args[0] != "acp" {
		t.Errorf("antigravity %+v", a)
	}
	if mine, ok := r.Get("mine"); !ok || mine.Installed {
		t.Errorf("mine %+v", mine)
	}
	env := c.env("s1", "http://127.0.0.1:3535", map[string]string{"Y": "2"})
	joined := strings.Join(env, " ")
	for _, want := range []string{"PADDOCK_CODEX_BASE_URL=http://127.0.0.1:3535/s/s1/v1", "X=1", "Y=2", "PADDOCK_SESSION=s1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("env lacks %s: %v", want, env)
		}
	}
}

// TestNativeDriver: a session of an agent Paddock has a driver of runs
// this executable with "acp-native <driver>" (here the test binary, which
// is the fake agent whatever its arguments) instead of the agent's
// command.
func TestNativeDriver(t *testing.T) {
	m := managerWith(t, Options{Self: acptest.Command()}, Agent{ID: "nat", Name: "Nat", Command: "/nonexistent/adapter", Native: "fake", Env: fakeEnv()})
	meta, ch := create(t, m, CreateRequest{Agent: "nat", Dir: t.TempDir(), Prompt: &PromptRequest{Text: "hello"}})
	if meta.Driver != "native" {
		t.Fatalf("driver %q", meta.Driver)
	}
	if text := until(t, m, ch, "", isKind(EventTurnEnd)); !strings.Contains(text, "hello") {
		t.Fatalf("native session answered %q", text)
	}
	if a := NativeAgent(Agent{Command: "x", Native: "codex"}, "/self"); a.Command != "/self" || a.Args[0] != "acp-native" || a.Args[1] != "codex" {
		t.Fatalf("NativeAgent %+v", a)
	}
	if a := NativeAgent(Agent{Command: "x"}, "/self"); a.Command != "x" {
		t.Fatalf("NativeAgent of an ACP agent %+v", a)
	}
}

// TestInstallRoutes: one-click install answers for agents the catalog
// knows; nothing is installed here (no usable installer is asked for).
func TestInstallRoutes(t *testing.T) {
	m := newManager(t)
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	post := func(id, body string) int {
		resp, err := http.Post(srv.URL+"/v1/agents/"+id+"/install", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := post("fake", `{}`); c != http.StatusNotFound {
		t.Fatalf("unknown agent: %d", c)
	}
	if c := post("goose", `{"via":"no-such-tool"}`); c != http.StatusBadRequest {
		t.Fatalf("no usable installer: %d", c)
	}
	resp, err := http.Get(srv.URL + "/v1/agents/goose/install")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("no job yet: %d", resp.StatusCode)
	}
}

// TestMachineTerminal: a machine's own shell opens in the home folder,
// with no agent session.
func TestMachineTerminal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	m := newManager(t)
	ctx := context.Background()
	info, err := m.StartTerminal(ctx, MachineTerm, TermRequest{Name: "shell", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	if info.Dir != home || info.Kind != TermShell || info.Session != MachineTerm {
		t.Fatalf("info %+v", info)
	}
	if _, err := m.StartTerminal(ctx, MachineTerm, TermRequest{Name: "agent"}); err == nil {
		t.Fatal("an agent terminal on a machine")
	}
	if err := m.KillTerminal(ctx, MachineTerm, "shell"); err != nil {
		t.Fatal(err)
	}
}

// TestAgentSetup: pool points an agent's own config at the gateway (and
// keeps the default); direct puts the config back. HOME is a temp dir.
func TestAgentSetup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	reg := &Registry{agents: map[string]Agent{}}
	m, err := New(Options{Home: t.TempDir(), Registry: reg, Gateway: "http://127.0.0.1:3535"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	if _, err := m.SetUp("goose", "pool", ""); err == nil {
		t.Fatal("pool without a model")
	}
	s, err := m.SetUp("goose", "pool", "group/coding")
	if err != nil {
		t.Fatal(err)
	}
	if s.Mode != "pool" || !s.Wireable || !s.Wired || !s.Gateway || len(s.Changes) == 0 || !strings.HasPrefix(s.Changes[0], home) {
		t.Fatalf("pool %+v", s)
	}
	if d, _ := m.Defaults(); d["goose"].Model != "group/coding" || d["goose"].Direct {
		t.Fatalf("default %+v", d["goose"])
	}
	s, err = m.SetUp("goose", "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Mode != "direct" || s.Wired || s.Gateway {
		t.Fatalf("direct %+v", s)
	}
	// Claude Code takes the gateway at launch: only the default changes.
	if s, err := m.SetUp("claude", "direct", ""); err != nil || s.Wireable || len(s.Changes) != 0 {
		t.Fatalf("claude %+v %v", s, err)
	}
}

// A Claude Code or Codex session recorded before 0.0.22 through the
// program's ACP adapter (no driver) reads as Paddock's driver's and
// resumes the same conversation through it: the adapter's session id is
// the program's own, which the driver loads (claude --resume, Codex's
// thread/resume).
func TestAdapterSessionResumesOnDriver(t *testing.T) {
	for _, program := range []string{"claude", "codex"} {
		t.Run(program, func(t *testing.T) {
			m := managerWith(t, Options{Self: acptest.Command()}, Agent{ID: program, Name: program, Command: "/nonexistent/" + program, Native: program, Env: fakeEnv()})
			now := time.Now().UTC()
			old := Meta{ID: "a0b1c2d3e4f5", Agent: program, AgentName: program, Dir: t.TempDir(), ACPSession: "conv-1",
				PermissionMode: ModeAsk, Status: StatusStopped, Created: now, Updated: now}
			if err := m.store.Save(old); err != nil {
				t.Fatal(err)
			}
			if got, err := m.store.Load(old.ID); err != nil || got.Driver != "native" {
				t.Fatalf("an adapter's session reads as driver %q (%v)", got.Driver, err)
			}
			ctx := context.Background()
			if _, err := m.Resume(ctx, old.ID); err != nil {
				t.Fatal(err)
			}
			ch, err := m.Events(ctx, old.ID, 0)
			if err != nil {
				t.Fatal(err)
			}
			nextEvent(t, ch, isKind(EventReady))
			if err := m.Prompt(ctx, old.ID, PromptRequest{Text: "launch"}); err != nil {
				t.Fatal(err)
			}
			launch := until(t, m, ch, "", isKind(EventTurnEnd))
			if !strings.Contains(launch, `"sessionId":"conv-1"`) {
				t.Errorf("not the same conversation:\n%s", launch)
			}
			if !strings.Contains(launch, "args: acp-native "+program) {
				t.Errorf("not through Paddock's driver:\n%s", launch)
			}
			if meta, _ := m.Session(old.ID); meta.Driver != "native" {
				t.Errorf("driver %q", meta.Driver)
			}
		})
	}
}
