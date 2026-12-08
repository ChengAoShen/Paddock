package client

import (
	"encoding/json"
	"testing"
	"time"
)

// folder feeds a conversation events, a second apart.
type folder struct {
	c   *conversation
	seq int64
}

func newFolder() *folder { return &folder{c: newConversation()} }

func (f *folder) event(kind string, data any) {
	f.seq++
	d, _ := json.Marshal(data)
	t := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC).Add(time.Duration(f.seq) * time.Second)
	f.c.apply(AgentdEvent{Seq: f.seq, Time: t, Kind: kind, Data: d}, func(h string) string { return "att:" + h })
}

func (f *folder) update(v map[string]any) { f.event("update", map[string]any{"update": v}) }

func textOut(s string) []any {
	return []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": s}}}
}

// Output marked as more adds to a running tool's; the result replaces it.
func TestFoldStreamedOutput(t *testing.T) {
	f := newFolder()
	more := map[string]any{"paddock": map[string]any{"append": true}}
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "Run go test ./...", "kind": "execute", "status": "in_progress"})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "content": textOut("ok  a\n"), "_meta": more})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "content": textOut("ok  b\n"), "_meta": more})
	tc := f.c.items[0].Tool
	if tc.Output != "ok  a\nok  b\n" || tc.Status != "in_progress" {
		t.Fatalf("while running: %q, %s", tc.Output, tc.Status)
	}
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed", "content": textOut("ok  a\nok  b\nPASS")})
	if tc.Output != "ok  a\nok  b\nPASS" || tc.Status != "completed" {
		t.Fatalf("done: %q, %s", tc.Output, tc.Status)
	}
}

// A tool call that runs an ACP terminal shows the terminal's output,
// whether the output or the call's mention of the terminal comes first.
func TestFoldTerminalOutput(t *testing.T) {
	f := newFolder()
	term := func(id string) []any { return []any{map[string]any{"type": "terminal", "terminalId": id}} }
	zero, two := 0, 2
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "npm test", "kind": "execute", "status": "in_progress", "content": term("term-1")})
	f.event("terminal_output", map[string]any{"terminal": "term-1", "output": "1 passing\n"})
	f.event("terminal_output", map[string]any{"terminal": "term-1", "output": "1 failing\n", "exit": map[string]any{"exitCode": two}})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "failed"})
	if got := f.c.items[0].Tool.Output; got != "1 passing\n1 failing\n[exit code 2]" {
		t.Fatalf("output %q", got)
	}
	f.event("terminal_output", map[string]any{"terminal": "term-2", "output": "early\n", "exit": map[string]any{"exitCode": zero}})
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c2", "title": "ls", "kind": "execute", "status": "completed", "content": term("term-2")})
	if got := f.c.items[1].Tool.Output; got != "early\n" {
		t.Fatalf("output that came first %q", got)
	}
}
