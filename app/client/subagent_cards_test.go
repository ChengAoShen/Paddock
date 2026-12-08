package client

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func subOf(t *testing.T, f *folder, i int) *SubAgentRef {
	t.Helper()
	if i >= len(f.c.items) || f.c.items[i].Kind != "subagent" {
		kinds := []string{}
		for _, it := range f.c.items {
			kinds = append(kinds, it.Kind)
		}
		t.Fatalf("items %v: want a sub-agent at %d", kinds, i)
	}
	return f.c.items[i].Sub
}

// Claude's sub-agent: its text and thinking, forwarded as subagent_updates
// of its Task call, are the card's latest message; its steps open to what
// a tool call has (input, output, diff, images).
func TestFoldClaudeSubagentSays(t *testing.T) {
	f := newFolder()
	cc := func(name, parent string) map[string]any {
		m := map[string]any{"toolName": name}
		if parent != "" {
			m["parentToolUseId"] = parent
		}
		return map[string]any{"claudeCode": m}
	}
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "Task", "kind": "think", "status": "in_progress", "_meta": cc("Task", "")})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "title": "Map sign-in", "kind": "think", "status": "in_progress",
		"rawInput": map[string]any{"subagent_type": "Explore", "description": "Map sign-in", "prompt": "map it"}, "_meta": cc("Task", "")})
	f.update(map[string]any{"sessionUpdate": "subagent_update", "toolCallId": "t1", "thought": "Where is the handler?"})
	if s := subOf(t, f, 0); s.Live != "Where is the handler?" || s.LiveKind != "thought" {
		t.Fatalf("after a thought: %+v", s)
	}
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "r1", "title": "Read h.go", "kind": "read", "status": "in_progress",
		"rawInput": map[string]any{"file_path": "h.go"}, "_meta": cc("Read", "t1")})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "r1", "status": "completed", "content": append(textOut("package h"),
		map[string]any{"type": "content", "content": map[string]any{"type": "image", "data": "aGk=", "mimeType": "image/png"}}), "_meta": cc("Read", "t1")})
	if s := subOf(t, f, 0); s.Live != "Read h.go" || s.LiveKind != "tool" {
		t.Fatalf("after a step: %+v", s)
	}
	f.update(map[string]any{"sessionUpdate": "subagent_update", "toolCallId": "t1", "message": "The handler is h.go."})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "status": "completed", "content": textOut("**Found** it: h.go"), "_meta": cc("Task", "")})
	if len(f.c.items) != 1 {
		t.Fatalf("a sub-agent's text or steps became items: %d", len(f.c.items))
	}
	s := subOf(t, f, 0)
	if s.Name != "Explore" || s.Task != "Map sign-in" || s.Status != StatusDone || s.Tools != 1 || s.Message != "The handler is h.go." || s.Final != "**Found** it: h.go" {
		t.Fatalf("card %+v", s)
	}
	st := s.Steps[0]
	if !strings.Contains(st.Input, "h.go") || st.Output != "package h" || len(st.Images) != 1 || st.Images[0].URL == "" {
		t.Fatalf("step %+v", st)
	}
}

// Codex's spawned agent: the call stays in progress while the agent works,
// its thread's calls are steps (named by _meta.paddock), its messages the
// latest message, and an update ends the call with the agent's last words.
func TestFoldCodexSubagent(t *testing.T) {
	f := newFolder()
	in := map[string]any{"subagent_type": "general-purpose", "description": "Review the diff", "prompt": "Review the diff\nand report"}
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "sp1", "title": "Spawn agent", "kind": "other", "status": "in_progress", "rawInput": in})
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "th:c1", "title": "Run git diff", "kind": "execute", "status": "in_progress",
		"_meta": map[string]any{"paddock": map[string]any{"parentToolCallId": "sp1"}}})
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "th:c1", "status": "completed", "content": textOut("+a"),
		"_meta": map[string]any{"paddock": map[string]any{"parentToolCallId": "sp1"}}})
	f.update(map[string]any{"sessionUpdate": "subagent_update", "toolCallId": "sp1", "message": "Looks fine."})
	if s := subOf(t, f, 0); s.Status != StatusRunning || s.Name != "Sub-agent" || s.Task != "Review the diff" || len(s.Steps) != 1 || s.Steps[0].Output != "+a" || s.Live != "Looks fine." {
		t.Fatalf("while it works: %+v", s)
	}
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "sp1", "status": "completed", "content": textOut("Looks fine.")})
	if s := subOf(t, f, 0); s.Status != StatusDone || s.Final != "Looks fine." || len(f.c.items) != 1 {
		t.Fatalf("done: %+v (%d items)", s, len(f.c.items))
	}
}

// Any other agent's spawn tool is a card too, with what is known: a call
// that began as a tool row becomes the card once its input says so, and a
// subagent_update tells its status.
func TestFoldGenericSubagent(t *testing.T) {
	f := newFolder()
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "k1", "title": "task", "kind": "other", "status": "pending"})
	if f.c.items[0].Kind != "tool" {
		t.Fatalf("a bare task call is a tool row, got %s", f.c.items[0].Kind)
	}
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "k1", "status": "in_progress", "rawInput": map[string]any{"prompt": "write the tests"}})
	if s := subOf(t, f, 0); s.Status != StatusRunning || len(f.c.items) != 1 {
		t.Fatalf("converted: %+v", s)
	}
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "k2", "title": "spawn_agent", "kind": "other", "status": "in_progress"})
	f.update(map[string]any{"sessionUpdate": "subagent_update", "toolCallId": "k2", "status": "failed"})
	if s := subOf(t, f, 1); s.Status != StatusError {
		t.Fatalf("spawn_agent: %+v", s)
	}
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "x1", "title": "Read a.go", "kind": "read", "status": "completed"})
	if f.c.items[2].Kind != "tool" {
		t.Fatal("a read is a tool row")
	}
}

// Paddock's delegate tool starts a session of its own: its row becomes a
// card that opens it once the answer says which.
func TestFoldDelegateCard(t *testing.T) {
	f := newFolder()
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "d1", "title": "paddock: delegate", "kind": "other", "status": "in_progress",
		"rawInput": map[string]any{"task": "Add the tests\nplease", "agent": "codex"}})
	if f.c.items[0].Kind != "tool" {
		t.Fatalf("before its answer: %s", f.c.items[0].Kind)
	}
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "d1", "status": "completed",
		"content": textOut("{\n  \"started\": \"Tests\",\n  \"session\": \"s-42\"\n}")})
	s := subOf(t, f, 0)
	if s.SessionID != "s-42" || s.Name != "Tests" || s.Task != "Add the tests" || len(s.Steps) != 0 {
		t.Fatalf("card %+v", s)
	}
	f.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "d1", "status": "completed"})
	if len(f.c.items) != 1 || subOf(t, f, 0).SessionID != "s-42" {
		t.Fatal("a later update spoiled the card")
	}
	// Handed to a teammate: no session, so it stays a row.
	f.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "d2", "title": "paddock: delegate", "kind": "other", "status": "completed",
		"content": textOut("Task sent to Bob; they will report back to you.")})
	if f.c.items[1].Kind != "tool" {
		t.Fatalf("to a teammate: %s", f.c.items[1].Kind)
	}
}

// The tree (internal/team, TestSubagentFixtures) and the cards read the
// same tool calls and agree on which start a sub-agent.
func TestSubagentFixtures(t *testing.T) {
	b, err := os.ReadFile("../../internal/subagent/testdata/calls.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx []struct {
		Name       string          `json:"name"`
		Title      string          `json:"title"`
		ClaudeTool string          `json:"claudeTool"`
		Input      json.RawMessage `json:"input"`
		Subagent   bool            `json:"subagent"`
	}
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	for _, x := range fx {
		f := newFolder()
		u := map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": x.Title, "kind": "other", "status": "in_progress",
			"_meta": map[string]any{"claudeCode": map[string]any{"toolName": x.ClaudeTool}}}
		if len(x.Input) > 0 && string(x.Input) != "null" {
			u["rawInput"] = x.Input
		}
		f.update(u)
		if got := f.c.items[0].Kind == "subagent"; got != x.Subagent {
			t.Errorf("%s: the card says %v, the fixture %v", x.Name, got, x.Subagent)
		}
	}
}
