package claudebridge

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"paddock/internal/translate"
)

// TestCacheHitLongSession measures how much of a long Claude Code
// conversation through the bridge would be read from the prompt cache.
// It replays a scripted conversation of about 40 requests on the fake
// claude: tool loops, Claude Code's own trailing system messages, an
// effort change, a reply echoed with other whitespace, a cancelled turn
// ("No response requested."), a tool loaded by ToolSearch mid-call, the
// conversation's waiting run let go for another, and its idle run let go.
//
// The fake bills no tokens, so they are modelled as Anthropic bills them:
// a request that goes on in its run reads the prefix the run sent before
// and writes only what is new; a request told the conversation again in
// full (Turn.OnResend) reads only the system prompt and the tools and
// writes the rest. Tokens are estimated at 4 bytes each.
//
//	go test ./internal/claudebridge -run TestCacheHitLongSession -v
//
// PADDOCK_CACHEHIT_OUT=<file> also appends the numbers as JSON lines, to
// compare one commit with another (REPORT-用量-magpie-0.0.21 (git history)).
func TestCacheHitLongSession(t *testing.T) {
	for _, mode := range testModes() {
		if mode == modeNoTap {
			continue
		}
		t.Run(mode, func(t *testing.T) {
			m := runCacheScript(t, mode)
			t.Logf("mode=%s requests=%d resends=%d hit=%.1f%% read=%d write=%d", mode, m.Requests, m.Resends, m.Hit(), m.Read, m.Write)
			for _, w := range m.Why {
				t.Logf("  resend: %s", w)
			}
			if f := os.Getenv("PADDOCK_CACHEHIT_OUT"); f != "" {
				b, _ := json.Marshal(map[string]any{"mode": mode, "requests": m.Requests, "resends": m.Resends,
					"hit": m.Hit(), "read": m.Read, "write": m.Write, "why": m.Why})
				fh, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
				if err == nil {
					fh.Write(append(b, '\n'))
					fh.Close()
				}
			}
			if m.Requests < 30 {
				t.Fatalf("the script ran %d requests", m.Requests)
			}
		})
	}
}

type cacheMeter struct {
	Requests, Resends int
	Read, Write       int64
	Why               []string
	prev              int64 // what the conversation's run had sent before
}

func (m *cacheMeter) Hit() float64 {
	if m.Read+m.Write == 0 {
		return 0
	}
	return float64(m.Read) / float64(m.Read+m.Write) * 100
}

func estTokens(v any) int64 {
	b, _ := json.Marshal(v)
	return int64(len(b) / 4)
}

// count bills one request whose whole prompt is ctx tokens, sys of them
// the system prompt and tools.
func (m *cacheMeter) count(ctx, sys int64, resent string, label string) {
	m.Requests++
	switch {
	case resent != "":
		m.Resends++
		m.Why = append(m.Why, label+": "+resent)
		m.Read += sys
		m.Write += max(ctx-sys, 0)
	case m.prev == 0:
		m.Write += ctx
	default:
		m.Read += min(m.prev, ctx)
		m.Write += max(ctx-m.prev, 0)
	}
	m.prev = ctx
}

// cacheReplyOf reads a reply stream: its text and its tool calls.
func cacheReplyOf(body string) (string, []translate.Block) {
	var said strings.Builder
	var calls []translate.Block
	for _, line := range strings.Split(body, "\n") {
		d, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var e translate.StreamEvent
		if json.Unmarshal([]byte(d), &e) != nil {
			continue
		}
		if e.Delta != nil {
			said.WriteString(e.Delta.Text)
		}
		if e.ContentBlock != nil && e.ContentBlock.Type == "tool_use" {
			calls = append(calls, *e.ContentBlock)
		}
	}
	return said.String(), calls
}

func runCacheScript(t *testing.T, mode string) *cacheMeter {
	b := newFakeMode(t, 1, mode)
	b.opt.RoomPark = 50 * time.Millisecond
	sys := translate.SystemPrompt{{Type: "text", Text: strings.Repeat("You are a careful coding agent. Follow the project's rules. ", 1200)}}
	tools := []translate.Tool{echoTool}
	for i := 0; i < 8; i++ {
		tools = append(tools, translate.Tool{Name: fmt.Sprintf("tool_%d", i), Description: strings.Repeat("Does a thing. ", 80),
			InputSchema: json.RawMessage(`{"type":"object","properties":{"x":{"type":"string"}}}`)})
	}
	req := translate.MsgRequest{Model: "claude-sonnet-5-5", System: sys, Tools: tools}
	m := &cacheMeter{}
	effort := ""
	serve := func(label string) (string, []translate.Block) {
		t.Helper()
		var resent string
		rep := b.Serve(context.Background(), Turn{Model: req.Model, Req: req, Effort: effort, OnResend: func(why string) { resent = why }})
		body := readAll(t, rep)
		if rep.Status != 200 {
			t.Fatalf("%s: status %d: %s", label, rep.Status, body)
		}
		m.count(estTokens(req), estTokens(req.System)+estTokens(req.Tools), resent, label)
		return cacheReplyOf(body)
	}
	user := func(s string) { req.Messages = append(req.Messages, translate.Message{Role: "user", Content: text(s)}) }
	said := func(s string) {
		req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: text(s)})
	}
	// other is another conversation that needs the bridge's one place
	other := func(n int) {
		o := translate.MsgRequest{Model: req.Model, System: translate.SystemPrompt{{Type: "text", Text: "be brief"}},
			Messages: []translate.Message{{Role: "user", Content: text(fmt.Sprintf("another conversation %d", n))}}}
		rep := b.Serve(context.Background(), Turn{Model: o.Model, Req: o})
		readAll(t, rep)
	}

	user("Let's start: look at the project.")
	reply, _ := serve("first")
	said(reply)
	for i := 1; i <= 16; i++ {
		id := fmt.Sprintf("m%d", i)
		switch i {
		case 5:
			effort = "high" // the person picks another effort
		case 9:
			// a cancelled turn: Claude Code's own reply to it
			user("never mind that")
			said("No response requested.")
		case 15:
			other(i) // the conversation's idle run is let go for another
		}
		user("please use tool as " + id + fmt.Sprintf(" (step %d: %s)", i, strings.Repeat("details ", 40)))
		_, calls := serve(fmt.Sprintf("turn %d", i))
		useID := "toolu_" + id
		if len(calls) > 0 && calls[0].ID != "" {
			useID = calls[0].ID
		}
		req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: translate.Content{{Type: "tool_use", ID: useID, Name: "echo", Input: json.RawMessage(`{"text":"ping"}`)}}})
		if i == 13 {
			other(i) // the run waiting on the tool's result is let go
		}
		if i == 11 {
			// ToolSearch loaded a deferred tool: the request brings it
			req.Tools = append(req.Tools, translate.Tool{Name: "loaded_late", Description: "Loaded by ToolSearch", InputSchema: json.RawMessage(`{"type":"object"}`)})
		}
		out := text(strings.Repeat(fmt.Sprintf("result line %d\n", i), 60))
		req.Messages = append(req.Messages, translate.Message{Role: "user", Content: translate.Content{{Type: "tool_result", ToolUseID: useID, Content: &out}}})
		if i%3 == 0 {
			// Claude Code's own tails after a tool result
			req.Messages = append(req.Messages, translate.Message{Role: "system", Content: text("# Environment update\nPrimary working directory: /tmp/w" + id)})
		}
		reply, _ := serve(fmt.Sprintf("results %d", i))
		if i == 7 {
			reply = strings.Join(strings.Fields(reply), "\n") // echoed with other whitespace
		}
		said(reply)
	}
	user("Sum it up.")
	serve("last")
	return m
}
