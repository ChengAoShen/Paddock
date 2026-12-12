package team

import (
	"encoding/json"
	"maps"
	"os"
	"testing"

	"paddock/internal/acp"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// The tree and the conversation's cards (app/client, TestSubagentFixtures)
// read the same tool calls and must say the same of each.
func TestSubagentFixtures(t *testing.T) {
	b, err := os.ReadFile("../subagent/testdata/calls.json")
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
	for _, f := range fx {
		raw, _ := json.Marshal(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": f.Title,
			"_meta": map[string]any{"claudeCode": map[string]any{"toolName": f.ClaudeTool}}})
		if _, ok := subagentOf(raw, store.Block{Name: f.Title, Input: f.Input}); ok != f.Subagent {
			t.Errorf("%s: the tree says %v, the fixture %v", f.Name, ok, f.Subagent)
		}
	}
}

// A sub-agent that has ended stays ended: its parent's conversation
// played once more (a resume, a reconnect) brings the same tool calls
// again from their start, and must neither run it again nor add another.
func TestSubagentReplayKeepsEnded(t *testing.T) {
	e := newEnv(t)
	row := store.Session{ID: "parent000001", Agent: "fake", Status: "running"}
	e.h.db.PutSession(row)
	info := subagentInfo{Type: "Explore", Description: "Explore the code", Prompt: "look around"}
	m := &store.Message{}
	play := func() {
		for _, c := range []struct{ id, status string }{
			{"tc1", acp.ToolPending}, {"tc1", acp.ToolInProgress}, {"tc1", acp.ToolCompleted},
			{"tc2", acp.ToolPending}, {"tc2", acp.ToolFailed},
			{"tc3", acp.ToolPending},
		} {
			e.h.subagentNode(row, store.Block{ID: c.id, Name: "Task", Status: c.status}, info, m)
		}
	}
	seen := func() map[string]string {
		kids, _ := e.h.db.Children(row.ID)
		got := map[string]string{}
		for _, k := range kids {
			got[k.ID] = k.Status
		}
		return got
	}
	play()
	want := map[string]string{row.ID + ":tc1": "done", row.ID + ":tc2": "error", row.ID + ":tc3": "running"}
	first := seen()
	if !maps.Equal(first, want) {
		t.Fatalf("played once: %v, want %v", first, want)
	}
	// each replayed call is checked as it comes, not only at the end
	for _, c := range []struct{ id, status string }{{"tc1", acp.ToolPending}, {"tc2", acp.ToolInProgress}} {
		e.h.subagentNode(row, store.Block{ID: c.id, Name: "Task", Status: c.status}, info, m)
		if got := seen(); !maps.Equal(got, want) {
			t.Fatalf("%s played again as %s: %v, want %v", c.id, c.status, got, want)
		}
	}
	play()
	if got := seen(); !maps.Equal(got, want) {
		t.Errorf("played twice: %v, want %v", got, want)
	}

	// a background one that was stopped is not running again by a late
	// word of its task, yet its task's real end still reaches it
	bg := row.ID + ":tc4"
	e.h.db.PutSession(store.Session{ID: bg, Parent: row.ID, Kind: store.KindSubagent, Origin: "background", Status: "stopped", ToolCall: "tc4", Agent: "fake"})
	e.h.backgroundSubagent(row, &acp.AsyncTask{ToolCallID: "tc4", State: acp.TaskRunning})
	if s, _ := e.h.db.Session(bg); s.Status != "stopped" {
		t.Errorf("stopped background sub-agent running again: %q", s.Status)
	}
	e.h.subagentNode(row, store.Block{ID: "tc4", Name: "Task", Status: acp.ToolPending}, info, m)
	if s, _ := e.h.db.Session(bg); s.Status != "stopped" {
		t.Errorf("stopped background sub-agent running again by its call: %q", s.Status)
	}
	e.h.backgroundSubagent(row, &acp.AsyncTask{ToolCallID: "tc4", State: acp.TaskCompleted, Summary: "all good"})
	if s, _ := e.h.db.Session(bg); s.Status != "done" || s.ReportSummary != "all good" {
		t.Errorf("task's end lost: %q %q", s.Status, s.ReportSummary)
	}
}

func TestIdleParentSettlesUntrackedSubagent(t *testing.T) {
	e := newEnv(t)
	row := store.Session{ID: "parent000001", Agent: "fake", Status: "running"}
	e.h.db.PutSession(row)
	e.h.db.PutSession(store.Session{ID: row.ID + ":tc1", Parent: row.ID, Kind: store.KindSubagent, Origin: "subagent", ToolCall: "tc1", Status: "running"})
	e.h.ingest(agentd.Event{Session: row.ID, Kind: agentd.EventStatus, Data: json.RawMessage(`{"status":"idle"}`)})
	if child, _ := e.h.db.Session(row.ID + ":tc1"); child.Status != "stopped" {
		t.Fatalf("untracked child of idle parent: %q", child.Status)
	}
}
