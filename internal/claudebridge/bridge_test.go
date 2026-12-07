package claudebridge

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/claudebridge/fakeclaude"
	"paddock/internal/translate"
)

func TestMain(m *testing.M) {
	if fakeclaude.Active() {
		fakeclaude.Main()
	}
	os.Exit(m.Run())
}

func newFake(t *testing.T, max int) *Bridge {
	t.Helper()
	b := New(Options{Binary: os.Args[0], Env: []string{"FAKE_CLAUDE=1"}, MaxRuns: max, RoomWait: 5 * time.Second})
	t.Cleanup(func() {
		b.mu.Lock()
		for r := range b.runs {
			r.kill()
		}
		b.mu.Unlock()
	})
	return b
}

func text(s string) translate.Content { return translate.Content{{Type: "text", Text: s}} }

func readAll(t *testing.T, r *Reply) string {
	t.Helper()
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	return string(b)
}

var echoTool = translate.Tool{Name: "echo", Description: "echo", InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)}

func TestPlainTurnAndNextTurnInSameRun(t *testing.T) {
	b := newFake(t, 4)
	var mu sync.Mutex
	var got []Limit
	on := func(ls []Limit) { mu.Lock(); got = append(got, ls...); mu.Unlock() }
	req := translate.MsgRequest{Model: "claude-haiku-5-5", System: translate.SystemPrompt{{Type: "text", Text: "be brief"}},
		Messages: []translate.Message{{Role: "user", Content: text("hi there")}}}
	rep := b.Serve(context.Background(), Turn{Model: req.Model, Req: req, OnLimits: on})
	if rep.Status != 200 {
		t.Fatalf("status %d: %s", rep.Status, readAll(t, rep))
	}
	body := readAll(t, rep)
	if !strings.Contains(body, "turn=1") || !strings.Contains(body, "event: message_stop") {
		t.Fatalf("body %s", body)
	}
	// the reply as the agent echoes it, and a new question
	var said strings.Builder
	for _, line := range strings.Split(body, "\n") {
		if d, ok := strings.CutPrefix(line, "data: "); ok {
			var e translate.StreamEvent
			if json.Unmarshal([]byte(d), &e) == nil && e.Delta != nil {
				said.WriteString(e.Delta.Text)
			}
		}
	}
	req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: text(said.String())},
		translate.Message{Role: "user", Content: text("again")})
	rep = b.Serve(context.Background(), Turn{Model: req.Model, Req: req, OnLimits: on})
	body = readAll(t, rep)
	if !strings.Contains(body, "turn=2") || !strings.Contains(body, `said=\"again\"`) {
		t.Fatalf("next turn did not go on in the run: %s", body)
	}
	mu.Lock()
	defer mu.Unlock()
	found := false
	for _, l := range got {
		if l.Kind == "five_hour" && l.Used == 25 && l.ResetsAt.UTC().Year() == 2100 {
			found = true
		}
	}
	if !found {
		t.Fatalf("limits %+v", got)
	}
}

func TestToolRoundTrip(t *testing.T) {
	b := newFake(t, 4)
	req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool},
		Messages: []translate.Message{{Role: "user", Content: text("please use tool")}}}
	rep := b.Serve(context.Background(), Turn{Model: "m", Req: req})
	body := readAll(t, rep)
	if !strings.Contains(body, `"name":"echo"`) || !strings.Contains(body, `"stop_reason":"tool_use"`) || strings.Contains(body, "mcp__paddock__") {
		t.Fatalf("first reply %s", body)
	}
	inner := text("pong")
	req.Messages = append(req.Messages,
		translate.Message{Role: "assistant", Content: translate.Content{{Type: "tool_use", ID: "toolu_fake1", Name: "echo", Input: json.RawMessage(`{"text":"ping"}`)}}},
		translate.Message{Role: "user", Content: translate.Content{{Type: "tool_result", ToolUseID: "toolu_fake1", Content: &inner}}})
	rep = b.Serve(context.Background(), Turn{Model: "m", Req: req})
	body = readAll(t, rep)
	if rep.Status != 200 || !strings.Contains(body, "tool said: ") || !strings.Contains(body, "pong") {
		t.Fatalf("second reply %d %s", rep.Status, body)
	}
	b.mu.Lock()
	n := len(b.runs)
	b.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d runs, want the one that waited", n)
	}
}

func TestNewRunIsToldTheHistory(t *testing.T) {
	b := newFake(t, 4)
	req := translate.MsgRequest{Model: "m", Messages: []translate.Message{
		{Role: "user", Content: text("first")}, {Role: "assistant", Content: text("an answer no run gave")},
		{Role: "user", Content: text("second")}}}
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
	if !strings.Contains(body, "turn=1") || !strings.Contains(body, "current_turn") {
		t.Fatalf("%s", body)
	}
	p := firstPrompt(req)
	s, _ := json.Marshal(p)
	if !strings.Contains(string(s), "conversation_history") || !strings.Contains(string(s), "Assistant: an answer no run gave") {
		t.Fatalf("prompt %s", s)
	}
}

func TestRejectedIsRateLimited(t *testing.T) {
	b := newFake(t, 4)
	req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("FAIL_LIMIT")}}}
	rep := b.Serve(context.Background(), Turn{Model: "m", Req: req})
	if rep.Status != 429 || rep.Header.Get("Retry-After") == "" || rep.Header.Get("anthropic-ratelimit-unified-status") != "rejected" {
		t.Fatalf("%d %v", rep.Status, rep.Header)
	}
}

func TestConfigDirAndRoom(t *testing.T) {
	b := newFake(t, 1)
	dir := t.TempDir()
	for i, d := range []string{dir, ""} {
		req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("conversation " + string(rune('a'+i)))}}}
		rep := b.Serve(context.Background(), Turn{ConfigDir: d, Model: "m", Req: req})
		body := readAll(t, rep)
		if rep.Status != 200 || !strings.Contains(body, "dir="+d+" ") {
			t.Fatalf("%d %s", rep.Status, body)
		}
	}
}

func TestNames(t *testing.T) {
	if bridgeName("Bash") != "Bash" || bridgeName("mcp__linear__get") != "mcp__linear__get" {
		t.Fatal("plain names changed")
	}
	a, c := bridgeName("fs/read"), bridgeName("fs_read")
	if a == c || strings.ContainsAny(a, "/.") || len(a) > 51 {
		t.Fatalf("%q %q", a, c)
	}
	s := objectSchema(json.RawMessage(`{"oneOf":[{"type":"object","properties":{"a":{}}},{"type":"object","properties":{"b":{}}}]}`))
	p := s["properties"].(map[string]any)
	if s["type"] != "object" || p["a"] == nil || p["b"] == nil {
		t.Fatalf("%v", s)
	}
}

func TestSystemTextDropsClaudeCodeLines(t *testing.T) {
	m := translate.MsgRequest{System: translate.SystemPrompt{
		{Type: "text", Text: "x-anthropic-billing-header: cc_version=2.1"},
		{Type: "text", Text: "You are Claude Code, Anthropic's official CLI for Claude.\nDo things."}},
		Tools: []translate.Tool{echoTool}, ToolChoice: &translate.ToolChoice{Type: "any"}}
	s := systemText(m)
	if strings.Contains(s, "billing") || strings.Contains(s, "official CLI") || !strings.HasPrefix(s, "Do things.") || !strings.Contains(s, "calling one of your tools") {
		t.Fatalf("%q", s)
	}
}

func TestParseLimits(t *testing.T) {
	ls := ParseLimits(json.RawMessage(`{"status":"rejected","rateLimitType":"seven_day_opus","resetsAt":2000000000}`))
	if len(ls) != 1 || ls[0].Used != 100 || ls[0].Kind != "seven_day_opus" {
		t.Fatalf("%+v", ls)
	}
}

func TestWarm(t *testing.T) {
	b := newFake(t, 1)
	if err := b.Warm(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
}
