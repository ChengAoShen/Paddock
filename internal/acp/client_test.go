package acp_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
)

func TestMain(m *testing.M) {
	if acptest.IsAgent() {
		acptest.Main()
		return
	}
	os.Exit(m.Run())
}

// recorder is a Handler that keeps updates and answers permission with a
// fixed choice (or waits for cancellation when answer is "").
type recorder struct {
	mu      sync.Mutex
	updates []acp.SessionUpdate
	perms   []acp.RequestPermissionRequest
	answer  string
}

func (r *recorder) SessionUpdate(n acp.SessionNotification) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.updates = append(r.updates, n.Update)
}

func (r *recorder) RequestPermission(ctx context.Context, req acp.RequestPermissionRequest) (acp.PermissionOutcome, error) {
	r.mu.Lock()
	r.perms = append(r.perms, req)
	ans := r.answer
	r.mu.Unlock()
	if ans == "" {
		<-ctx.Done()
		return acp.PermissionOutcome{}, ctx.Err()
	}
	o, _ := acp.PickOption(req.Options, ans)
	return acp.Selected(o.OptionID), nil
}

func (r *recorder) text(kind string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	for _, u := range r.updates {
		if u.Kind == kind && u.Content != nil {
			b.WriteString(u.Content.Text)
		}
	}
	return b.String()
}

func start(t *testing.T, h acp.Handler) (*acp.Client, string, string) {
	t.Helper()
	dir := t.TempDir()
	c, err := acp.Start(acp.Options{Command: acptest.Command(), Args: acptest.Args(), Env: acptest.Env(), Dir: dir, Handler: h})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	info, err := c.Initialize(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !info.AgentCapabilities.LoadSession || !info.AgentCapabilities.PromptCapabilities.Image || len(info.AuthMethods) != 1 {
		t.Fatalf("capabilities: %+v", info)
	}
	if err := c.Authenticate(ctx, info.AuthMethods[0].ID); err != nil {
		t.Fatal(err)
	}
	s, err := c.NewSession(ctx, acp.NewSessionRequest{Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	return c, s.SessionID, dir
}

func TestWorkTurn(t *testing.T) {
	r := &recorder{answer: acp.AllowOnce}
	c, sid, dir := start(t, r)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := c.Prompt(ctx, sid, []acp.ContentBlock{acp.TextBlock("work please")})
	if err != nil {
		t.Fatal(err)
	}
	if res.StopReason != acp.StopEndTurn {
		t.Fatalf("stop reason %q", res.StopReason)
	}
	if res.Usage == nil || res.Usage.InputTokens != 20 || res.Usage.OutputTokens != 10 {
		t.Fatalf("usage %+v", res.Usage)
	}
	msg := r.text(acp.UpdateAgentMessage)
	for _, want := range []string{"Hello world.", "permission: yes", "read: there\n", `terminal: exit=3`, `out`, `err`} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	if r.text(acp.UpdateAgentThought) != "thinking..." {
		t.Errorf("thought %q", r.text(acp.UpdateAgentThought))
	}
	b, err := os.ReadFile(filepath.Join(dir, "hello.txt"))
	if err != nil || string(b) != "hi\nthere\n" {
		t.Fatalf("hello.txt = %q, %v", b, err)
	}
	kinds := map[string]int{}
	for _, u := range r.updates {
		kinds[u.Kind]++
		if u.Kind == acp.UpdateToolCallUpdate && u.ToolCall.Status == acp.ToolCompleted {
			if len(u.ToolCall.Content) != 1 || u.ToolCall.Content[0].Type != "diff" {
				t.Errorf("tool content %+v", u.ToolCall.Content)
			}
		}
		if u.Kind == acp.UpdatePlan && (len(u.Plan) != 1 || u.Plan[0].Status != "completed") {
			t.Errorf("plan %+v", u.Plan)
		}
	}
	for _, k := range []string{acp.UpdateToolCall, acp.UpdateToolCallUpdate, acp.UpdatePlan, "some_future_update"} {
		if kinds[k] == 0 {
			t.Errorf("no %s update (got %v)", k, kinds)
		}
	}
	if len(r.perms) != 1 || r.perms[0].ToolCall.ToolCallID != "t1" {
		t.Errorf("permission requests %+v", r.perms)
	}
}

func TestRejectAndConfine(t *testing.T) {
	r := &recorder{answer: "reject"}
	c, sid, dir := start(t, r)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Prompt(ctx, sid, []acp.ContentBlock{acp.TextBlock("work")}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.text(acp.UpdateAgentMessage), "permission: selected no") {
		t.Errorf("reject not honoured: %s", r.text(acp.UpdateAgentMessage))
	}
	if _, err := os.Stat(filepath.Join(dir, "hello.txt")); err == nil {
		t.Error("file written despite reject")
	}
	if _, err := c.Prompt(ctx, sid, []acp.ContentBlock{acp.TextBlock("outside")}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.text(acp.UpdateAgentMessage), "outside the session directory") {
		t.Errorf("write outside not refused: %s", r.text(acp.UpdateAgentMessage))
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.txt")); err == nil {
		t.Error("escaped the session directory")
	}
}

func TestCancelAnswersPendingPermission(t *testing.T) {
	r := &recorder{} // never answers
	c, sid, _ := start(t, r)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go func() {
		for {
			r.mu.Lock()
			n := len(r.perms)
			r.mu.Unlock()
			if n > 0 {
				_ = c.Cancel(sid)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	res, err := c.Prompt(ctx, sid, []acp.ContentBlock{acp.TextBlock("wait")})
	if err != nil {
		t.Fatal(err)
	}
	if res.StopReason != acp.StopCancelled {
		t.Fatalf("stop reason %q", res.StopReason)
	}
}

// Ending a prompt's context stops its turn: before the prompt is sent it
// is not sent at all (a cancel ahead of the prompt is ignored by the agent,
// and a Stop pressed while the turn was starting was lost); after, the
// agent is told and the turn ends cancelled.
func TestPromptContextStopsTheTurn(t *testing.T) {
	r := &recorder{} // never answers
	c, sid, _ := start(t, r)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := c.Prompt(gone, sid, []acp.ContentBlock{acp.TextBlock("wait")})
	if err != nil || res.StopReason != acp.StopCancelled {
		t.Fatalf("stopped before sending: %+v %v", res, err)
	}
	r.mu.Lock()
	n := len(r.perms)
	r.mu.Unlock()
	if n != 0 {
		t.Fatal("the prompt reached the agent")
	}

	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	go func() {
		for {
			r.mu.Lock()
			n := len(r.perms)
			r.mu.Unlock()
			if n > 0 {
				stop()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	res, err = c.Prompt(ctx, sid, []acp.ContentBlock{acp.TextBlock("wait")})
	if err != nil || res.StopReason != acp.StopCancelled {
		t.Fatalf("stopped while running: %+v %v", res, err)
	}
	if res, err = c.Prompt(context.Background(), sid, []acp.ContentBlock{acp.TextBlock("hi")}); err != nil || res.StopReason != acp.StopEndTurn {
		t.Fatalf("the next turn: %+v %v", res, err)
	}
}

func TestImagesModelsModes(t *testing.T) {
	r := &recorder{}
	c, sid, _ := start(t, r)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Prompt(ctx, sid, []acp.ContentBlock{acp.TextBlock("look"), acp.ImageBlock("iVBORw0KGgo=", "image/png"),
		acp.ResourceBlock("file:///x.go", "text/x-go", "package x")}); err != nil {
		t.Fatal(err)
	}
	if got := r.text(acp.UpdateAgentMessage); got != "echo: look [resource file:///x.go] images=image/png" {
		t.Errorf("echo %q", got)
	}
	avail, cur := c.Models(sid)
	if len(avail) != 2 || cur != "fake-small" {
		t.Fatalf("models %v %q", avail, cur)
	}
	if err := c.SetModel(ctx, sid, "fake large"); err != nil {
		t.Fatal(err)
	}
	if _, cur := c.Models(sid); cur != "fake-large" {
		t.Errorf("model now %q", cur)
	}
	if err := c.SetModel(ctx, sid, "nope"); err == nil {
		t.Error("unknown model accepted")
	}
	if err := c.SetMode(ctx, sid, "plan"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if m := c.Modes(sid); m == nil || m.CurrentModeID != "plan" {
		t.Errorf("mode %+v", m)
	}
}

func TestLoadSession(t *testing.T) {
	r := &recorder{}
	c, _, dir := start(t, r)
	if !c.CanLoad() {
		t.Fatal("cannot load")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.LoadSession(ctx, acp.LoadSessionRequest{SessionID: "old-1", Cwd: dir}); err != nil {
		t.Fatal(err)
	}
	if r.text(acp.UpdateUserMessage) != "earlier prompt" {
		t.Errorf("no replay: %q", r.text(acp.UpdateUserMessage))
	}
}

func TestAgentExit(t *testing.T) {
	c, err := acp.Start(acp.Options{Command: "sh", Args: []string{"-c", "exit 2"}, Handler: &recorder{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx); err == nil {
		t.Fatal("initialize succeeded against a dead agent")
	}
	<-c.Done()
}

func TestConfine(t *testing.T) {
	root := t.TempDir()
	out := t.TempDir()
	if err := os.Symlink(out, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/etc/passwd", filepath.Join(root, "..", "x"), filepath.Join(root, "link", "f")} {
		if _, err := acp.Confine(root, p); err == nil {
			t.Errorf("%s allowed", p)
		}
	}
	for _, p := range []string{filepath.Join(root, "a", "b.txt"), "rel.txt", root} {
		if _, err := acp.Confine(root, p); err != nil {
			t.Errorf("%s refused: %v", p, err)
		}
	}
}

// watcher is a recorder that also takes terminals' output.
type watcher struct {
	recorder
	out  strings.Builder
	exit *acp.ExitStatus
}

func (w *watcher) TerminalOutput(session, id, out string, exit *acp.ExitStatus) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.out.WriteString(out)
	if exit != nil {
		w.exit = exit
	}
}

// A handler that watches terminals gets a command's output and its exit.
func TestTerminalWatcher(t *testing.T) {
	w := &watcher{recorder: recorder{answer: acp.AllowOnce}}
	c, sid, _ := start(t, w)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Prompt(ctx, sid, []acp.ContentBlock{acp.TextBlock("work please")}); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if out := w.out.String(); !strings.Contains(out, "out") || !strings.Contains(out, "err") {
		t.Errorf("watched output %q", out)
	}
	if w.exit == nil || w.exit.ExitCode == nil || *w.exit.ExitCode != 3 {
		t.Errorf("watched exit %+v", w.exit)
	}
}
