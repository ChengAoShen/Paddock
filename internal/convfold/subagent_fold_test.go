package convfold

import (
	"encoding/json"
	"testing"
	"time"
)

// A Task call and the calls its sub-agent makes fold into one sub-agent
// item with steps; the conversation shows none of the steps.
func TestFoldSubagent(t *testing.T) {
	c := newConversation()
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	seq := int64(0)
	up := func(sec int, v map[string]any) {
		seq++
		d, _ := json.Marshal(map[string]any{"update": v})
		c.apply(AgentdEvent{Seq: seq, Time: t0.Add(time.Duration(sec) * time.Second), Kind: "update", Data: d}, nil)
	}
	meta := func(name, parent string) map[string]any {
		m := map[string]any{"toolName": name}
		if parent != "" {
			m["parentToolUseId"] = parent
		}
		return map[string]any{"claudeCode": m}
	}
	up(0, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "task1", "title": "Map the sign-in flow", "kind": "think", "status": "pending",
		"rawInput": map[string]any{"subagent_type": "Explore", "description": "Map the sign-in flow", "prompt": "…"}, "_meta": meta("Task", "")})
	up(2, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "r1", "title": "Read auth.go", "kind": "read", "status": "pending", "_meta": meta("Read", "task1")})
	up(3, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "r1", "status": "completed"})
	up(4, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "g1", "title": "grep session", "kind": "search", "status": "pending", "_meta": meta("Grep", "task1")})
	up(30, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "task1", "status": "completed",
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "Sign-in goes through /login → auth.Login."}}}})
	up(31, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "e1", "title": "Edit auth.go", "kind": "edit", "status": "pending", "_meta": meta("Edit", "")})

	if len(c.items) != 2 || c.items[0].Kind != "subagent" || c.items[1].Kind != "tool" {
		kinds := []string{}
		for _, it := range c.items {
			kinds = append(kinds, it.Kind)
		}
		t.Fatalf("items %v: want subagent, tool", kinds)
	}
	s := c.items[0].Sub
	if s.Name != "Explore" || s.Task != "Map the sign-in flow" || s.Status != StatusDone || s.Tools != 2 || s.Duration != 30 {
		t.Fatalf("sub %+v", s)
	}
	if s.Summary != "Sign-in goes through /login → auth.Login." {
		t.Fatalf("summary %q", s.Summary)
	}
	if len(s.Steps) != 2 || s.Steps[0].Status != "completed" || s.Steps[1].Title != "grep session" {
		t.Fatalf("steps %+v %+v", s.Steps[0], s.Steps[1])
	}
}
