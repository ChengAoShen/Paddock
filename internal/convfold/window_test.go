package convfold

import (
	"encoding/json"
	"fmt"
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
	got := CapText(s)
	if len(got) > MaxItemText+len("…") || !strings.HasSuffix(s, strings.TrimPrefix(got, "…")) {
		t.Fatalf("capText kept %d bytes", len(got))
	}
}

// A diff keeps its first MaxItemText bytes, in whole lines, and says it
// goes on; a short one stays as it is.
func TestCapDiff(t *testing.T) {
	if d := UnifiedDiff("a.go", "x\n", "y\n"); capDiff(d) != d {
		t.Fatalf("a short diff changed: %q", capDiff(d))
	}
	old := strings.Repeat("old line\n", 20000)
	d := capDiff(UnifiedDiff("big.txt", old, strings.Repeat("new line\n", 20000)))
	if len(d) > MaxItemText+8 {
		t.Fatalf("diff kept %d bytes, cap %d", len(d), MaxItemText)
	}
	if !strings.HasSuffix(d, "\n…\n") {
		t.Fatalf("a cut diff ends in a whole line and the mark: %q", d[len(d)-40:])
	}
}
