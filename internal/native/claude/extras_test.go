package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
)

// The structured extras taken from Orca: idle frames, replays, "now"
// steering, rewind and fork, the mode after a plan, catch-up, and the
// probe that gates them.

// A prompt sent right after a result, before Claude Code says that it is
// idle, is not ended by that late word; one with no result still ends.
func TestLateIdleEndsNoOtherTurn(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	for range 2 {
		if _, err := c.prompt(s.SessionID, acp.TextBlock("late-idle")); err != nil {
			t.Fatal(err)
		}
		c.take()
		if stop, err := c.prompt(s.SessionID, acp.TextBlock("max")); err != nil || stop != acp.StopMaxTokens {
			t.Fatalf("the next turn ended as %q, %v", stop, err)
		}
		if _, err := c.prompt(s.SessionID, acp.TextBlock("noresult")); err != nil {
			t.Fatal(err)
		}
	}
}

// A turn that ends with Claude Code going idle, and no result, ends.
func TestIdleEndsTurnWithoutResult(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	done := make(chan string, 1)
	go func() {
		stop, err := c.prompt(s.SessionID, acp.TextBlock("noresult"))
		if err != nil {
			stop = "error: " + err.Error()
		}
		done <- stop
	}()
	if stop := ended(t, done); stop != acp.StopEndTurn {
		t.Fatalf("stop = %q", stop)
	}
	if got := c.text(); got != "Working" {
		t.Fatalf("text %q", got)
	}
	// The session goes on.
	c.take()
	if stop, err := c.prompt(s.SessionID, acp.TextBlock("ping")); err != nil || stop != acp.StopEndTurn || c.text() != "echo: ping" {
		t.Fatalf("after: %q %v %q", stop, err, c.text())
	}
}

// Replayed user lines are not shown: no user message comes back, and
// the text is the reply alone.
func TestReplayNotShown(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if _, err := c.prompt(s.SessionID, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.text(), "--replay-user-messages") {
		t.Fatalf("no --replay-user-messages: %q", c.text())
	}
	c.take()
	if _, err := c.prompt(s.SessionID, acp.TextBlock("hello")); err != nil {
		t.Fatal(err)
	}
	for _, u := range c.take() {
		if u == acp.UpdateUserMessage || strings.Contains(u, "hello") {
			t.Fatalf("the prompt came back: %q", u)
		}
	}
}

// A replay, not the result's queued count, says a steered message was
// taken: a result that counts nothing queued, before the message's replay,
// does not end the prompt.
func TestReplayConfirmsSteer(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	done := c.running(s.SessionID, "late")
	if res := c.steer(s.SessionID, "and this"); res.Outcome != acp.SteerInjected {
		t.Fatalf("steer = %+v", res)
	}
	if stop := ended(t, done); stop != acp.StopEndTurn {
		t.Fatalf("stop = %q", stop)
	}
	if got := c.text(); !strings.Contains(got, "then: ") {
		t.Fatalf("text %q", got)
	}

	// A result that counts nothing queued comes before the replay: the
	// turn goes on to answer the message all the same.
	c.take()
	done = c.running(s.SessionID, "unread")
	c.steer(s.SessionID, "keep going")
	if stop := ended(t, done); stop != acp.StopEndTurn {
		t.Fatalf("stop = %q", stop)
	}
	if got := c.text(); !strings.Contains(got, "then: ") || !strings.Contains(got, "keep going") {
		t.Fatalf("the prompt ended before the replayed message was answered: %q", got)
	}
}

// A steer of priority "now" moves the main conversation's foreground
// sub-agents and commands to the background first; "next" moves nothing.
func TestSteerNow(t *testing.T) {
	for _, pri := range []string{acp.SteerNow, acp.SteerNext} {
		c := newClient(t)
		s := c.newSession(t.TempDir())
		done := c.running(s.SessionID, "fg")
		req := acp.SteeringRequest{SessionID: s.SessionID, Prompt: []acp.ContentBlock{acp.TextBlock("stop that")}, Meta: &acp.SteeringMeta{}}
		req.Meta.Steering.Priority = pri
		var res acp.SteeringResponse
		c.call(acp.SteeringMethod, req, &res)
		if res.Outcome != acp.SteerInjected {
			t.Fatalf("%s: steer = %+v", pri, res)
		}
		if stop := ended(t, done); stop != acp.StopEndTurn {
			t.Fatalf("%s: stop = %q", pri, stop)
		}
		want := " moved= priority=next"
		if pri == acp.SteerNow {
			want = " moved=tu1,tu2 priority=now"
		}
		if got := c.text(); !strings.HasSuffix(got, want) {
			t.Fatalf("%s: text %q, want it to end %q", pri, got, want)
		}
	}
}

// session/new with fork and resumeAt starts a copy of the conversation,
// cut after the message, under the new session's id; session/load with
// resumeAt cuts the session's own. Later starts resume the session.
func TestForkAndRewind(t *testing.T) {
	c := newClient(t)
	var res acp.NewSessionResponse
	c.call("session/new", acp.NewSessionRequest{Cwd: t.TempDir(), McpServers: []acp.McpServer{},
		Meta: json.RawMessage(`{"paddock":{"fork":"src-1","resumeAt":"msg-7"}}`)}, &res)
	if _, err := c.prompt(res.SessionID, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	if txt, want := c.text(), "--resume src-1 --fork-session --session-id "+res.SessionID+" --resume-session-at msg-7"; !strings.Contains(txt, want) {
		t.Fatalf("args %q lack %q", txt, want)
	}
	// After the first prompt a start resumes the session itself.
	sess := newSession(&agent{}, "new-1", t.TempDir(), nil)
	sess.fork, sess.resumeAt, sess.caps = "src-1", "msg-7", caps{replay: true, fork: true, resumeAt: true}
	if args := strings.Join(sess.args(), " "); !strings.Contains(args, "--resume src-1 --fork-session --session-id new-1 --resume-session-at msg-7") {
		t.Fatalf("before the first prompt: %s", args)
	}
	sess.prompted, sess.fork, sess.resumeAt = true, "", ""
	if args := strings.Join(sess.args(), " "); !strings.Contains(args, "--resume new-1") || strings.Contains(args, "fork") || strings.Contains(args, "resume-session-at") {
		t.Fatalf("after the first prompt: %s", args)
	}

	c.take()
	c.call("session/load", acp.LoadSessionRequest{SessionID: "abc-123", Cwd: t.TempDir(), McpServers: []acp.McpServer{},
		Meta: json.RawMessage(`{"paddock":{"resumeAt":"msg-3","fork":"ignored"}}`)}, &acp.LoadSessionResponse{})
	if _, err := c.prompt("abc-123", acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	if txt := c.text(); !strings.Contains(txt, "--resume abc-123 --resume-session-at msg-3") || strings.Contains(txt, "fork") {
		t.Fatalf("load args %q", txt)
	}
}

// An older Claude Code without the flags still runs: no
// --replay-user-messages, and the steered message's queued count decides
// as before. A fork it can't do is refused.
func TestOlderClaudeCode(t *testing.T) {
	t.Setenv("FAKE_VERSION", "2.0.1")
	t.Setenv("FAKE_HELP", "Usage: claude [options]\n  --resume <id>")
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if _, err := c.prompt(s.SessionID, acp.TextBlock("args")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(c.text(), "--replay-user-messages") {
		t.Fatalf("an older Claude Code got --replay-user-messages: %q", c.text())
	}
	c.take()
	done := c.running(s.SessionID, "late")
	c.steer(s.SessionID, "and this")
	if stop := ended(t, done); stop != acp.StopEndTurn || !strings.Contains(c.text(), "then: ") {
		t.Fatalf("stop %q text %q", stop, c.text())
	}
	err := c.try("session/new", acp.NewSessionRequest{Cwd: t.TempDir(), McpServers: []acp.McpServer{},
		Meta: json.RawMessage(`{"paddock":{"fork":"src-1"}}`)}, &acp.NewSessionResponse{})
	if err == nil || !strings.Contains(err.Error(), "--fork-session") {
		t.Fatalf("fork on an older Claude Code: %v", err)
	}
}

// The probe: a version from capsChecked on has every part; an older one
// what its --help names.
func TestCapsOf(t *testing.T) {
	env := append(os.Environ(), fakeEnv+"=1", "FAKE_VERSION=2.1.347")
	if c := capsOf(os.Args[0], nil, env); !c.replay || !c.fork || !c.resumeAt {
		t.Fatalf("2.1.347: %+v", c)
	}
	env = append(os.Environ(), fakeEnv+"=1", "FAKE_VERSION=2.1.100", "FAKE_HELP=  --replay-user-messages  Re-emit")
	if c := capsOf(os.Args[0], nil, env); !c.replay || c.fork || c.resumeAt {
		t.Fatalf("2.1.100 with replay only: %+v", c)
	}
	env = append(os.Environ(), fakeEnv+"=1", "FAKE_VERSION=2.1.100", "FAKE_HELP=  --fork-session  When resuming")
	if c := capsOf(os.Args[0], nil, env); c.replay || !c.fork || !c.resumeAt {
		t.Fatalf("2.1.100 with fork only: %+v", c)
	}
}

// An approved plan goes back to the mode the session had before plan
// mode: Auto gets an option of its own, first; another mode's option
// comes first.
func TestPlanRestoresMode(t *testing.T) {
	for _, before := range []string{modeAuto, modeDefault} {
		c := newClient(t)
		s := c.newSession(t.TempDir())
		for _, m := range []string{before, modePlan} {
			c.call("session/set_mode", acp.SetModeRequest{SessionID: s.SessionID, ModeID: m}, &map[string]any{})
		}
		c.mu.Lock()
		c.answer = func(ctx context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
			return acp.RequestPermissionResponse{Outcome: acp.Selected(req.Options[0].OptionID)}, nil
		}
		c.mu.Unlock()
		if _, err := c.prompt(s.SessionID, acp.TextBlock("plan")); err != nil {
			t.Fatal(err)
		}
		c.mu.Lock()
		opts := c.perms[len(c.perms)-1].Options
		c.mu.Unlock()
		var ids []string
		for _, o := range opts {
			ids = append(ids, o.OptionID)
		}
		if ids[0] != before || ids[len(ids)-1] != optReject || len(slices.Compact(slices.Sorted(slices.Values(ids)))) != len(ids) {
			t.Fatalf("%s: options %q", before, ids)
		}
		if got := c.text(); got != "mode="+before {
			t.Fatalf("%s: text %q", before, got)
		}
	}
}

// A run that went on while Paddock was closed: on session/load the
// transcript rows after the last line the driver saw are told, after the
// load returns; prompts, sub-agent rows, and rows before it are not.
func TestCatchUp(t *testing.T) {
	seenDir := filepath.Join(t.TempDir(), "claude-seen")
	t.Setenv("PADDOCK_TEST_SEEN", seenDir)
	c := newClient(t)
	sid := "abc-123"
	dir := t.TempDir()
	proj := filepath.Join(os.Getenv("HOME"), ".claude", "projects", projectDir(dir))
	if err := os.MkdirAll(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	row := func(typ, uuid string, msg any, extra ...string) string {
		m := map[string]any{"type": typ, "uuid": uuid, "sessionId": sid, "message": msg}
		for i := 0; i+1 < len(extra); i += 2 {
			m[extra[i]] = extra[i+1] == "true"
		}
		b, _ := json.Marshal(m)
		return string(b) + "\n"
	}
	text := func(role, s string) map[string]any {
		return map[string]any{"role": role, "content": []any{map[string]any{"type": "text", "text": s}}}
	}
	var tr strings.Builder
	tr.WriteString(row("user", "u1", map[string]any{"role": "user", "content": "first"}))
	tr.WriteString(row("assistant", "u2", text("assistant", "seen before")))
	tr.WriteString(row("user", "u3", map[string]any{"role": "user", "content": "typed elsewhere"}))
	tr.WriteString(row("assistant", "u4", map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "tool_use", "id": "tu1", "name": "Bash", "input": map[string]any{"command": "make"}}}}))
	tr.WriteString(row("user", "u5", map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": "tu1", "content": "ok"}}}))
	tr.WriteString(row("assistant", "u6", text("assistant", "finished while closed")))
	tr.WriteString(row("assistant", "u7", text("assistant", "a sub-agent's"), "isSidechain", "true"))
	tr.WriteString(row("assistant", "u8", map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "tool_use", "id": "tu9", "name": "Bash", "input": map[string]any{"command": "sleep 9"}}}}))
	tr.WriteString(`{"type":"assistant","uuid":"u9","message":{"role":"assistant","content":[{"type":"text","text":"half wri`)
	if err := os.WriteFile(filepath.Join(proj, sid+".jsonl"), []byte(tr.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	seen := filepath.Join(seenDir, sid)
	if err := os.MkdirAll(filepath.Dir(seen), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(seen, []byte("u2"), 0o600); err != nil {
		t.Fatal(err)
	}

	c.call("session/load", acp.LoadSessionRequest{SessionID: sid, Cwd: dir, McpServers: []acp.McpServer{}}, &acp.LoadSessionResponse{})
	if got := c.text(); got != "" {
		t.Fatalf("told during the load: %q", got)
	}
	// The next request tells them first.
	c.call("session/set_mode", acp.SetModeRequest{SessionID: sid, ModeID: modeEdits}, &map[string]any{})
	got := strings.Join(c.take(), "\n")
	for _, want := range []string{"msg:finished while closed", "call:tu1:execute:in_progress", "upd:tu1::completed", "call:tu9:execute:in_progress", "upd:tu9::failed"} {
		if !strings.Contains(got, want) {
			t.Fatalf("catch-up lacks %q:\n%s", want, got)
		}
	}
	for _, not := range []string{"seen before", "typed elsewhere", "first", "sub-agent", "half wri"} {
		if strings.Contains(got, not) {
			t.Fatalf("catch-up told %q:\n%s", not, got)
		}
	}
	if b, _ := os.ReadFile(seen); string(b) != "u8" {
		t.Fatalf("seen = %q", b)
	}
	// Once only, and the seen line moves on with the live run.
	if _, err := c.prompt(sid, acp.TextBlock("ping")); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.take(), "\n"); strings.Contains(got, "finished while closed") {
		t.Fatalf("told twice:\n%s", got)
	}
}

// With no request after the load, the rows are told after catchUpDelay.
func TestCatchUpWithoutRequest(t *testing.T) {
	seenDir := filepath.Join(t.TempDir(), "claude-seen")
	t.Setenv("PADDOCK_TEST_SEEN", seenDir)
	c := newClient(t)
	dir := t.TempDir()
	proj := filepath.Join(os.Getenv("HOME"), ".claude", "projects", projectDir(dir))
	_ = os.MkdirAll(proj, 0o700)
	rows := `{"type":"assistant","uuid":"a1","message":{"role":"assistant","content":[{"type":"text","text":"old"}]}}` + "\n" +
		`{"type":"assistant","uuid":"a2","message":{"role":"assistant","content":[{"type":"text","text":"new"}]}}` + "\n"
	_ = os.WriteFile(filepath.Join(proj, "s-1.jsonl"), []byte(rows), 0o600)
	_ = os.MkdirAll(seenDir, 0o700)
	_ = os.WriteFile(filepath.Join(seenDir, "s-1"), []byte("a1"), 0o600)
	c.call("session/load", acp.LoadSessionRequest{SessionID: "s-1", Cwd: dir, McpServers: []acp.McpServer{}}, &acp.LoadSessionResponse{})
	for by := time.Now().Add(5 * time.Second); c.text() != "new"; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(by) {
			t.Fatalf("text %q", c.text())
		}
	}
}

// rowsAfter reads backward across chunks, keeps the order, and gives up
// past its budgets.
func TestRowsAfter(t *testing.T) {
	f := filepath.Join(t.TempDir(), "t.jsonl")
	var b strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&b, `{"uuid":"r%d","pad":"%s"}`+"\n", i, strings.Repeat("x", 80))
	}
	_ = os.WriteFile(f, []byte(b.String()), 0o600)
	rows, ok := rowsAfter(f, "r100", 16<<20, 5000)
	if !ok || len(rows) != 2899 {
		t.Fatalf("ok %v rows %d", ok, len(rows))
	}
	for i, r := range rows {
		if want := fmt.Sprintf(`"uuid":"r%d"`, i+101); !strings.Contains(string(r), want) {
			t.Fatalf("row %d = %s", i, r)
		}
	}
	if rows, ok := rowsAfter(f, "r2999", 16<<20, 5000); !ok || len(rows) != 0 {
		t.Fatalf("the last row: %v %d", ok, len(rows))
	}
	if _, ok := rowsAfter(f, "r100", 64<<10, 5000); ok {
		t.Fatal("found past the byte budget")
	}
	if _, ok := rowsAfter(f, "r100", 16<<20, 100); ok {
		t.Fatal("found past the row budget")
	}
	if _, ok := rowsAfter(f, "nope", 16<<20, 5000); ok {
		t.Fatal("found a row that is not there")
	}
}

// A reject rule holds under bypassPermissions, where Claude Code asks
// nothing: the -p child is given a PreToolUse hook (its own settings
// file), the driver asks the client (acp.RuleCheckMethod) and denies what
// a rule refuses. A client without the check refuses nothing.
func TestRejectRuleUnderBypass(t *testing.T) {
	c := newClient(t)
	var asked []acp.RuleCheckRequest
	c.rules = func(req acp.RuleCheckRequest) acp.RuleCheckResponse {
		c.mu.Lock()
		asked = append(asked, req)
		c.mu.Unlock()
		if strings.Contains(string(req.ToolCall.RawInput), "rm -rf") {
			return acp.RuleCheckResponse{Reject: true, Rule: "r1", Message: "rule r1 refuses this"}
		}
		return acp.RuleCheckResponse{}
	}
	s := c.newSession(t.TempDir())
	c.call("session/set_mode", acp.SetModeRequest{SessionID: s.SessionID, ModeID: "bypassPermissions"}, nil)
	if _, err := c.prompt(s.SessionID, acp.TextBlock("guarded")); err != nil {
		t.Fatal(err)
	}
	if got := c.text(); !strings.Contains(got, "hook: deny rule r1 refuses this") {
		t.Fatalf("text %q", got)
	}
	c.mu.Lock()
	n, perms := len(asked), len(c.perms)
	var title string
	if n > 0 {
		title = asked[0].ToolCall.Title
	}
	c.mu.Unlock()
	if n != 1 || perms != 0 || !strings.Contains(title, "rm -rf build") {
		t.Fatalf("checks %d %q, permission requests %d", n, title, perms)
	}

	c2 := newClient(t) // no rule check: nothing refused
	s2 := c2.newSession(t.TempDir())
	if _, err := c2.prompt(s2.SessionID, acp.TextBlock("guarded")); err != nil {
		t.Fatal(err)
	}
	if got := c2.text(); !strings.Contains(got, "hook:  ") {
		t.Fatalf("without a check: %q", got)
	}
}
