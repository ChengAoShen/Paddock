package claudebridge

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"paddock/internal/translate"
)

// The 1M variant, fast mode and effort reach Claude Code as it takes them:
// --model '<model>[1m]', --settings '{"fastMode":true}', --effort.
func TestTurnFlagsReachClaude(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		req := translate.MsgRequest{Model: "claude-opus-4-6", Messages: []translate.Message{{Role: "user", Content: text("hi")}}}
		body := readAll(t, b.Serve(context.Background(), Turn{Model: "claude-opus-4-6", Req: req, Long: true, Fast: true, Effort: "xhigh"}))
		if !strings.Contains(body, `model=claude-opus-4-6[1m] effort=xhigh fast=true`) {
			t.Fatalf("flags not passed: %s", body)
		}
		req.Messages[0].Content = text("plain")
		body = readAll(t, b.Serve(context.Background(), Turn{Model: "claude-opus-4-6", Req: req}))
		if !strings.Contains(body, `model=claude-opus-4-6 effort= fast=false`) {
			t.Fatalf("plain turn: %s", body)
		}
	})
}

// A thinking budget reads as the effort it is, up to max.
func TestEffortOfBudget(t *testing.T) {
	for budget, want := range map[int]string{2048: "low", 10000: "medium", 30000: "high", 60000: "xhigh", 120000: "max", 0: ""} {
		if got := effortOf(&translate.Thinking{Type: "enabled", BudgetTokens: budget}); got != want {
			t.Errorf("budget %d: %q want %q", budget, got, want)
		}
	}
}

// A next turn asking another effort or fast mode is not run in the idle
// run started without them: Claude Code was started with its flags.
func TestIdleRunKeepsItsFlags(t *testing.T) {
	b := newFake(t, 4)
	req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("one")}}}
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
	said := replyOf(body)
	req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: text(said)}, translate.Message{Role: "user", Content: text("two")})
	body = readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req, Fast: true}))
	if !strings.Contains(body, "turn=1") || !strings.Contains(body, "fast=true") {
		t.Fatalf("fast turn went on in the standard run: %s", body)
	}
}

// Claude Code's notification that fast mode fell back reaches the turn.
func TestFastFallbackNoticeReachesTurn(t *testing.T) {
	b := newFake(t, 4)
	var mu sync.Mutex
	var got []string
	req := translate.MsgRequest{Model: "claude-opus-5-5", Messages: []translate.Message{{Role: "user", Content: text("CREDITS_OUT")}}}
	body := readAll(t, b.Serve(context.Background(), Turn{Model: req.Model, Req: req, Fast: true,
		OnNotice: func(s string) { mu.Lock(); got = append(got, s); mu.Unlock() }}))
	if !strings.Contains(body, "turn=1") {
		t.Fatal(body)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || !strings.Contains(got[0], "Out of usage credits") {
		t.Fatalf("notices %q", got)
	}
}

// A conversation whose tool call was made on one account and whose result
// comes for another (the first used up meanwhile) is told in full to the
// new account's Claude Code; the old run's wait ends.
func TestMovedConversationIsToldItAll(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 4, mode)
		dirA, dirB := t.TempDir(), t.TempDir()
		req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool},
			Messages: []translate.Message{{Role: "user", Content: text("please use tool")}}}
		if body := readAll(t, b.Serve(context.Background(), Turn{ConfigDir: dirA, Model: "m", Req: req})); !strings.Contains(body, `"stop_reason":"tool_use"`) {
			t.Fatalf("first: %s", body)
		}
		inner := text("pong")
		req.Messages = append(req.Messages,
			translate.Message{Role: "assistant", Content: translate.Content{{Type: "tool_use", ID: "toolu_fake1", Name: "echo", Input: json.RawMessage(`{"text":"ping"}`)}}},
			translate.Message{Role: "user", Content: translate.Content{{Type: "tool_result", ToolUseID: "toolu_fake1", Content: &inner}}})
		body := readAll(t, b.Serve(context.Background(), Turn{ConfigDir: dirB, Model: "m", Req: req}))
		if !strings.Contains(body, "turn=1 dir="+dirB) {
			t.Fatalf("the new account did not answer: %s", body)
		}
		p, _ := json.Marshal(firstPrompt(req))
		if !strings.Contains(string(p), "please use tool") || !strings.Contains(string(p), "pong") {
			t.Fatalf("the new run was not told the conversation: %s", p)
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		for r := range b.runs {
			r.mu.Lock()
			st, dir := r.state, r.dir
			r.mu.Unlock()
			if dir == dirA && st == stWaiting {
				t.Fatal("the old account's run still waits")
			}
		}
	})
}

func replyOf(body string) string {
	var said strings.Builder
	for _, line := range strings.Split(body, "\n") {
		if d, ok := strings.CutPrefix(line, "data: "); ok {
			var e translate.StreamEvent
			if json.Unmarshal([]byte(d), &e) == nil && e.Delta != nil {
				said.WriteString(e.Delta.Text)
			}
		}
	}
	return said.String()
}
