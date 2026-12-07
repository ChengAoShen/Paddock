package client

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestConversationWindow(t *testing.T) {
	c := newConversation()
	now := time.Now()
	upd := func(seq int64, v any) {
		b, _ := json.Marshal(map[string]any{"update": v})
		c.apply(AgentdEvent{Seq: seq, Kind: "update", Time: now, Data: b}, func(h string) string { return h })
	}
	seq := int64(0)
	for i := range 3000 {
		seq++
		upd(seq, map[string]any{"sessionUpdate": "tool_call", "toolCallId": fmt.Sprintf("t%d", i), "title": "run", "status": "pending"})
		seq++
		upd(seq, map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "hello "}})
	}
	if n := len(c.items); n > MaxItems+trimSlack {
		t.Fatalf("%d items in memory, window is %d", n, MaxItems)
	}
	if c.dropped == 0 || c.dropped+len(c.items) != 6000 {
		t.Fatalf("dropped %d + kept %d != 6000", c.dropped, len(c.items))
	}
	if len(c.tools) > len(c.items) {
		t.Fatalf("tool index holds %d entries for %d items", len(c.tools), len(c.items))
	}
	// A late update to a tool still in the window lands on its item.
	seq++
	upd(seq, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t2999", "status": "completed"})
	i, ok := c.tools["t2999"]
	if !ok || c.items[i].Tool.ID != "t2999" || c.items[i].Tool.Status != "completed" {
		t.Fatalf("tool index points at the wrong item after trimming")
	}
	w := c.window()
	if w[0].ID != OlderItemID || !strings.Contains(w[0].Text, fmt.Sprint(c.dropped)) {
		t.Fatalf("window lacks the older notice: %+v", w[0])
	}
	// Ids stay unique and increasing after trimming.
	if itemSeq(w[len(w)-1].ID) != 6000 {
		t.Fatalf("last id %s, want i6000", w[len(w)-1].ID)
	}
}

func TestCapText(t *testing.T) {
	s := strings.Repeat("é", MaxItemText)
	got := capText(s)
	if len(got) > MaxItemText+len("…") || !strings.HasSuffix(s, strings.TrimPrefix(got, "…")) {
		t.Fatalf("capText kept %d bytes", len(got))
	}
}

// TestSoakBounded streams fast and checks the soak source (and so the
// window) stays bounded, and that closing it leaves no goroutines.
func TestSoakBounded(t *testing.T) {
	before := runtime.NumGoroutine()
	s := NewSoak(SoakOptions{Agents: 20, Rate: 400})
	ctx, cancel := context.WithCancel(context.Background())
	ch := s.Changes(ctx)
	deadline := time.After(2 * time.Second)
	reads := 0
loop:
	for {
		select {
		case c := <-ch:
			if c.Kind == "session" && reads%50 == 0 {
				if _, err := s.Session(ctx, c.SessionID); err != nil {
					t.Fatal(err)
				}
			}
			reads++
		case <-deadline:
			break loop
		}
	}
	events, maxItems := s.Stats()
	if events < 20*MaxItems {
		t.Fatalf("only %d events streamed", events)
	}
	if maxItems > MaxItems+trimSlack+1 {
		t.Fatalf("a session holds %d items", maxItems)
	}
	cancel()
	s.Close()
	for i := 0; i < 50 && runtime.NumGoroutine() > before; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Fatalf("%d goroutines left after Close (had %d)", n, before)
	}
}
