package claudebridge

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"paddock/internal/claudeauth"
	"paddock/internal/translate"
)

// TestSmokeRealClaude drives the machine's real, signed-in Claude Code
// through one tool round trip on haiku. It costs plan allowance, so it
// runs only when PADDOCK_SMOKE names the mode ("interactive" or "print").
func TestSmokeRealClaude(t *testing.T) {
	mode := os.Getenv("PADDOCK_SMOKE")
	if mode == "" {
		t.Skip("set PADDOCK_SMOKE=interactive|print to drive the real claude")
	}
	b := New(Options{Mode: mode, Log: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	defer func() {
		b.mu.Lock()
		for r := range b.runs {
			r.kill()
		}
		b.mu.Unlock()
		time.Sleep(time.Second)
	}()
	on := func(ls []claudeauth.Limit) {
		for _, l := range ls {
			t.Logf("limit %s used=%.4f%% status=%s resets=%s", l.Kind, l.Used, l.Status, l.ResetsAt.Format(time.RFC3339))
		}
	}
	req := translate.MsgRequest{Model: "haiku", System: translate.SystemPrompt{{Type: "text", Text: "You are terse."}},
		Tools:    []translate.Tool{echoTool},
		Messages: []translate.Message{{Role: "user", Content: text("Call the echo tool once with text \"ping\", then reply with exactly what it returned.")}}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	rep := b.Serve(ctx, Turn{Model: "haiku", Req: req, OnLimits: on})
	body := readAll(t, rep)
	t.Logf("first reply %d:\n%s", rep.Status, body)
	if rep.Status != 200 || !strings.Contains(body, `"tool_use"`) {
		t.Fatalf("no tool call")
	}
	var id string
	for _, line := range strings.Split(body, "\n") {
		if d, ok := strings.CutPrefix(line, "data: "); ok {
			var e translate.StreamEvent
			if json.Unmarshal([]byte(d), &e) == nil && e.ContentBlock != nil && e.ContentBlock.Type == "tool_use" {
				id = e.ContentBlock.ID
			}
		}
	}
	b.mu.Lock()
	for r := range b.runs {
		t.Logf("run tui=%v", r.tui)
		if mode == ModeInteractive && !r.tui {
			t.Errorf("the run is not the interactive mode")
		}
	}
	b.mu.Unlock()
	if m, ok := b.RunModeOf(""); ok {
		t.Logf("run mode %+v", m)
	}
	res := translate.Content{{Type: "text", Text: "pong-42"}}
	req.Messages = append(req.Messages,
		translate.Message{Role: "assistant", Content: translate.Content{{Type: "tool_use", ID: id, Name: "echo", Input: json.RawMessage(`{"text":"ping"}`)}}},
		translate.Message{Role: "user", Content: translate.Content{{Type: "tool_result", ToolUseID: id, Content: &res}}})
	rep = b.Serve(ctx, Turn{Model: "haiku", Req: req, OnLimits: on})
	body = readAll(t, rep)
	t.Logf("second reply %d:\n%s", rep.Status, body)
	if rep.Status != 200 || !strings.Contains(body, "pong-42") {
		t.Fatalf("the tool result didn't come back")
	}
}

// TestSmokeUsage prints the default account's plan windows as Anthropic's
// usage endpoint tells them (PADDOCK_SMOKE=usage).
func TestSmokeUsage(t *testing.T) {
	if os.Getenv("PADDOCK_SMOKE") != "usage" {
		t.Skip("set PADDOCK_SMOKE=usage to read the real account's windows")
	}
	ls, err := claudeauth.Usage(context.Background(), http.DefaultClient, os.Getenv("PADDOCK_SMOKE_DIR"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ls {
		t.Logf("usage %s used=%v resets=%s", l.Kind, l.Used, l.ResetsAt.Format(time.RFC3339))
	}
}
