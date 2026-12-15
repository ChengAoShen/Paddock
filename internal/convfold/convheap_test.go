package convfold

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// heavyConversation folds a long session of an agent at work: reads of
// source files, edits with their diffs, files written whole, commands
// with output, replies.
func heavyConversation(events int) *conversation {
	c := newConversation()
	now := time.Now()
	seq := int64(0)
	upd := func(v any) {
		seq++
		b, _ := json.Marshal(map[string]any{"update": v})
		c.apply(AgentdEvent{Seq: seq, Kind: "update", Time: now, Data: b}, func(h string) string { return h })
	}
	file := strings.Repeat("func f() { return strings.TrimSpace(x) } // some code here\n", 400) // ~24 KB
	for i := 0; seq < int64(events); i++ {
		id := fmt.Sprintf("t%d", i)
		switch i % 4 {
		case 0: // a read
			upd(map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "Read a.go", "kind": "read", "status": "pending",
				"rawInput": map[string]any{"file_path": "/x/a.go"}})
			upd(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed",
				"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": file}}}})
		case 1: // an edit
			upd(map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "Edit a.go", "kind": "edit", "status": "pending",
				"rawInput": map[string]any{"file_path": "/x/a.go", "old_string": file[:8000], "new_string": file[:8000] + "x"},
				"content":  []any{map[string]any{"type": "diff", "path": "/x/a.go", "oldText": file, "newText": file + "x\n"}}})
			upd(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"})
		case 2: // a file written whole
			upd(map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "Write b.go", "kind": "edit", "status": "pending",
				"rawInput": map[string]any{"file_path": "/x/b.go", "content": file},
				"content":  []any{map[string]any{"type": "diff", "path": "/x/b.go", "newText": file}}})
			upd(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"})
		case 3: // a command, then a reply
			upd(map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "go test ./...", "kind": "execute", "status": "pending",
				"rawInput": map[string]any{"command": "go test ./..."}})
			upd(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed",
				"rawOutput": map[string]any{"stdout": file[:6000]}})
			upd(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": strings.Repeat("done. ", 200)}})
		}
	}
	return c
}

func liveBytes() uint64 {
	runtime.GC()
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapAlloc
}

// TestConversationHeap says what one followed conversation holds in
// memory: HEAP_TEST=1 go test ./client -run TestConversationHeap -v
func TestConversationHeap(t *testing.T) {
	if os.Getenv("HEAP_TEST") == "" {
		t.Skip("HEAP_TEST not set")
	}
	before := liveBytes()
	var cs []*conversation
	for range 5 {
		cs = append(cs, heavyConversation(4000))
	}
	after := liveBytes()
	per := float64(after-before) / float64(len(cs)) / 1e6
	var input, output, diff, text int
	for _, it := range cs[0].items {
		text += len(it.Text)
		if it.Tool != nil {
			input += len(it.Tool.Input)
			output += len(it.Tool.Output)
			diff += len(it.Tool.Diff)
		}
	}
	t.Logf("%.1f MB a conversation (%d items): input %.1f MB, output %.1f MB, diff %.1f MB, text %.1f MB",
		per, len(cs[0].items), float64(input)/1e6, float64(output)/1e6, float64(diff)/1e6, float64(text)/1e6)
	w := cs[0].window()
	runtime.KeepAlive(cs)
	runtime.KeepAlive(w)
}

// A call's input and output keep MaxItemText, as an item's text does: a
// file of 2 MB written and read is not kept whole.
func TestToolInputOutputCapped(t *testing.T) {
	c := newConversation()
	big := strings.Repeat("é", 1<<20) // 2 MB
	for seq, v := range []map[string]any{
		{"sessionUpdate": "tool_call", "toolCallId": "w", "title": "Write a", "kind": "edit", "status": "pending", "rawInput": map[string]any{"file_path": "/a", "content": big}},
		{"sessionUpdate": "tool_call_update", "toolCallId": "w", "status": "completed", "content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": big}}}},
		{"sessionUpdate": "tool_call", "toolCallId": "r", "title": "Read a", "kind": "read", "status": "completed", "rawOutput": big},
	} {
		b, _ := json.Marshal(map[string]any{"update": v})
		c.apply(AgentdEvent{Seq: int64(seq + 1), Kind: "update", Time: time.Now(), Data: b}, func(h string) string { return h })
	}
	for _, it := range c.items {
		if tc := it.Tool; tc != nil && (len(tc.Input) > MaxItemText+8 || len(tc.Output) > MaxItemText+8) {
			t.Errorf("%s keeps input %d, output %d bytes", tc.ID, len(tc.Input), len(tc.Output))
		}
	}
	if tc := c.items[0].Tool; !strings.HasPrefix(tc.Input, "{") || !strings.Contains(tc.Input[:40], `"content"`) {
		t.Errorf("the input's start is not kept: %.40q", tc.Input)
	}
}
