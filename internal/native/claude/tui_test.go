//go:build darwin || linux

package claude

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/claudetui"
)

// saveClient is a client whose sessions decide their run mode by their
// launch and account, as in the app, and the session it opened.
func saveClient(t *testing.T) (*client, string) {
	t.Helper()
	c, sid, _ := saveClientIn(t)
	return c, sid
}

// saveClientIn is saveClient, and the session's folder.
func saveClientIn(t *testing.T) (*client, string, string) {
	t.Helper()
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")
	t.Setenv("ANTHROPIC_BASE_URL", "")
	c := newClientMode(t, "")
	dir := t.TempDir()
	return c, c.newSession(dir).SessionID, dir
}

// argsOf is the command line the fake interactive mode was started with.
func argsOf(t *testing.T, sid string) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(os.Getenv("HOME"), ".claude", "projects", "*", sid+".args"))
	if len(m) == 0 {
		return nil
	}
	b, _ := os.ReadFile(m[0])
	return strings.Split(string(b), "\n")
}

// The default direct run of a subscription's sign-in is Claude Code's
// interactive mode: no -p, no stream-json, the session's own settings file
// with the hooks; the reply comes from its transcript; the account's run
// mode is kept as interactive.
func TestSaveModeIsTheInteractiveMode(t *testing.T) {
	c, sid := saveClient(t)
	stop, err := c.prompt(sid, acp.TextBlock("hello there"))
	if err != nil || stop != acp.StopEndTurn {
		t.Fatalf("prompt = %q, %v", stop, err)
	}
	if got := c.text(); !strings.Contains(got, `hello turn=1 said="hello there" mode=tui`) {
		t.Fatalf("text %q", got)
	}
	args := argsOf(t, sid)
	joined := strings.Join(args, " ")
	for _, bad := range []string{"-p", "--input-format", "--output-format", "--permission-prompt-tool", "--include-partial-messages"} {
		for _, a := range args {
			if a == bad {
				t.Fatalf("interactive mode started with %s: %s", bad, joined)
			}
		}
	}
	if !strings.Contains(joined, "--session-id "+sid) || !strings.Contains(joined, "--settings ") || !strings.Contains(joined, "--permission-mode default") {
		t.Fatalf("args %s", joined)
	}
	for _, a := range args {
		if strings.Contains(a, "PADDOCK_HOOK_TOKEN=") || len(a) == 48 && !strings.Contains(a, "/") {
			t.Fatalf("the hooks' token is on the command line: %s", joined)
		}
	}
	// a second turn goes on in the same process
	if _, err := c.prompt(sid, acp.TextBlock("hello again")); err != nil {
		t.Fatal(err)
	}
	if got := c.text(); !strings.Contains(got, "turn=2") {
		t.Fatalf("second turn %q", got)
	}
}

// An approval Claude Code asks through its PermissionRequest hook is a
// permission request in Paddock's queue, on the tool call PreToolUse
// named: allowed, the tool runs; refused, it doesn't.
func TestSaveModeApprovals(t *testing.T) {
	c, sid := saveClient(t)
	for _, tc := range []struct{ pick, want string }{{"allow", "decision=allow"}, {"reject", "decision=deny"}} {
		c.mu.Lock()
		c.perms = nil
		pick := tc.pick
		c.answer = func(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
			return acp.RequestPermissionResponse{Outcome: acp.Selected(pick)}, nil
		}
		c.mu.Unlock()
		if _, err := c.prompt(sid, acp.TextBlock("run it")); err != nil {
			t.Fatal(err)
		}
		if got := c.text(); !strings.Contains(got, tc.want) {
			t.Fatalf("%s: text %q", tc.pick, got)
		}
		c.mu.Lock()
		perms := c.perms
		c.mu.Unlock()
		if len(perms) != 1 || !strings.HasPrefix(perms[0].ToolCall.ToolCallID, "toolu_") || strings.HasPrefix(perms[0].ToolCall.ToolCallID, "toolu_paddock") {
			t.Fatalf("%s: asked %+v", tc.pick, perms)
		}
	}
}

// The four modes and the plan switch: each is reached with Shift+Tab, as
// the footer shows it.
func TestSaveModeModes(t *testing.T) {
	c, sid := saveClient(t)
	for _, mode := range []string{modePlan, modeEdits, modeAuto, modeDefault} {
		c.call("session/set_mode", acp.SetModeRequest{SessionID: sid, ModeID: mode}, &map[string]any{})
		if _, err := c.prompt(sid, acp.TextBlock("mode")); err != nil {
			t.Fatal(err)
		}
		if got := c.text(); !strings.Contains(got, "mode="+mode) {
			t.Fatalf("set %s: %q", mode, got)
		}
	}
}

// A message written while a turn runs is queued in the prompt and read in
// that turn.
func TestSaveModeSteer(t *testing.T) {
	c, sid := saveClient(t)
	done := make(chan error, 1)
	go func() { _, err := c.prompt(sid, acp.TextBlock("slow")); done <- err }()
	time.Sleep(500 * time.Millisecond)
	var r acp.SteeringResponse
	c.call(acp.SteeringMethod, acp.SteeringRequest{SessionID: sid, Prompt: []acp.ContentBlock{acp.TextBlock("also this")}}, &r)
	if r.Outcome != acp.SteerInjected {
		t.Fatalf("steer = %+v", r)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := c.text(); !strings.Contains(got, "queued=also this") {
		t.Fatalf("text %q", got)
	}
}

// Stop is Esc: the turn ends cancelled.
func TestSaveModeInterrupt(t *testing.T) {
	c, sid := saveClient(t)
	done := make(chan string, 1)
	go func() { stop, _ := c.prompt(sid, acp.TextBlock("wait")); done <- stop }()
	time.Sleep(500 * time.Millisecond)
	_ = c.conn.Notify("session/cancel", acp.CancelNotification{SessionID: sid})
	select {
	case stop := <-done:
		if stop != acp.StopCancelled {
			t.Fatalf("stop %q", stop)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the turn didn't end")
	}
	if _, err := c.prompt(sid, acp.TextBlock("hello after")); err != nil {
		t.Fatal(err)
	}
}

// A sub-agent's transcript is read as it is written, under its call.
func TestSaveModeSubagent(t *testing.T) {
	c, sid := saveClient(t)
	if _, err := c.prompt(sid, acp.TextBlock("sub")); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, u := range c.take() {
		found = found || strings.Contains(u, "sub-agent found it") && strings.Contains(u, "toolu_sub1")
	}
	if !found {
		t.Fatal("the sub-agent's message wasn't told under its call")
	}
}

// The plan's limit is the turn's error, with the window told.
func TestSaveModeLimit(t *testing.T) {
	c, sid := saveClient(t)
	if _, err := c.prompt(sid, acp.TextBlock("limit")); err == nil || !strings.Contains(err.Error(), "session limit") {
		t.Fatalf("err %v", err)
	}
}

// An API key's session runs Compatible mode, and so does one set to it.
func TestCompatModeForAPIKeysAndSetting(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	c := newClientMode(t, "")
	s := c.newSession(t.TempDir())
	if _, err := c.prompt(s.SessionID, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	if got := c.text(); !strings.Contains(got, "-p --input-format stream-json") {
		t.Fatalf("an API key's session didn't run -p: %q", got)
	}
	t.Setenv("ANTHROPIC_API_KEY", "")
	c2 := newClientMode(t, "")
	var res acp.NewSessionResponse
	c2.call("session/new", acp.NewSessionRequest{Cwd: t.TempDir(), Meta: json.RawMessage(`{"paddock":{"runMode":"compat"}}`)}, &res)
	if _, err := c2.prompt(res.SessionID, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	if got := c2.text(); !strings.Contains(got, "-p --input-format stream-json") {
		t.Fatalf("a session set to Compatible mode didn't run -p: %q", got)
	}
}

// Save mode that can't start falls back to -p, told in the conversation,
// and the account rests on -p (claudetui.Steps) until it is tried again.
func TestSaveModeFallsBackWithBackoff(t *testing.T) {
	at := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	old := claudetui.Clock
	claudetui.Clock = func() time.Time { return at }
	t.Cleanup(func() { claudetui.Clock = old })
	t.Setenv("FAKE_TUI_FAIL", "1")
	t.Setenv("PADDOCK_TEST_STATE", filepath.Join(t.TempDir(), "modes.json"))
	c, sid := saveClient(t)
	if _, err := c.prompt(sid, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	updates := strings.Join(c.take(), "\n")
	if !strings.Contains(updates, "-p --input-format stream-json") || !strings.Contains(updates, compatTitle) || !strings.Contains(updates, whyTUIStart) {
		t.Fatalf("no fallback told: %s", updates)
	}
	// resting: the next session runs -p without trying, and says why
	t.Setenv("FAKE_TUI_FAIL", "")
	c2, sid2 := saveClient(t)
	_ = c2
	if _, err := c2.prompt(sid2, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	if u := strings.Join(c2.take(), "\n"); !strings.Contains(u, "-p --input-format") {
		t.Fatalf("not resting on -p: %s", u)
	}
	// a minute on, it is tried again
	at = at.Add(61 * time.Second)
	c3, sid3 := saveClient(t)
	if _, err := c3.prompt(sid3, acp.TextBlock("hello")); err != nil {
		t.Fatal(err)
	}
	if got := c3.text(); !strings.Contains(got, "mode=tui") {
		t.Fatalf("not tried again: %q", got)
	}
}

// A message Claude Code's prompt doesn't take runs its turn as -p; the
// next turn is Save mode again.
func TestSaveModeUntakenMessageRunsAsPrint(t *testing.T) {
	old := claudetui.SentWait
	claudetui.SentWait = 100 * time.Millisecond
	t.Cleanup(func() { claudetui.SentWait = old })
	t.Setenv("FAKE_IGNORE", "stuck")
	c, sid := saveClient(t)
	if _, err := c.prompt(sid, acp.TextBlock("args stuck")); err != nil {
		t.Fatal(err)
	}
	if u := strings.Join(c.take(), "\n"); !strings.Contains(u, "-p --input-format") || !strings.Contains(u, whyUntaken) {
		t.Fatalf("not run as -p: %s", u)
	}
}

// A slash command runs its turn in Compatible mode.
func TestSaveModeCommandRunsAsPrint(t *testing.T) {
	c, sid := saveClient(t)
	if _, err := c.prompt(sid, acp.TextBlock("/compact")); err != nil {
		t.Fatal(err)
	}
	if u := strings.Join(c.take(), "\n"); !strings.Contains(u, whyCommand) {
		t.Fatalf("no notice: %s", u)
	}
	if _, err := c.prompt(sid, acp.TextBlock("hello")); err != nil {
		t.Fatal(err)
	}
	if got := c.text(); !strings.Contains(got, "mode=tui") {
		t.Fatalf("the next turn isn't Save mode: %q", got)
	}
}

// A conversation opened again (Paddock restarted) resumes in Save mode:
// --resume, and only the new turn's rows are told.
func TestSaveModeResume(t *testing.T) {
	c, sid, dir := saveClientIn(t)
	home := os.Getenv("HOME")
	if _, err := c.prompt(sid, acp.TextBlock("hello first")); err != nil {
		t.Fatal(err)
	}
	c2 := newClientMode(t, "")
	t.Setenv("HOME", home) // the same Claude config folder
	c2.call("session/load", acp.LoadSessionRequest{SessionID: sid, Cwd: dir, McpServers: []acp.McpServer{}}, &map[string]any{})
	c2.take()
	if _, err := c2.prompt(sid, acp.TextBlock("hello second")); err != nil {
		t.Fatal(err)
	}
	got := c2.text()
	if !strings.Contains(got, `said="hello second"`) || strings.Contains(got, "hello first") {
		t.Fatalf("after resume: %q", got)
	}
	if args := strings.Join(argsOf(t, sid), " "); !strings.Contains(args, "--resume "+sid) {
		t.Fatalf("not resumed: %s", args)
	}
}
