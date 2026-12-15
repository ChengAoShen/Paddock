package convfold

import "testing"

// A prompt handed over after a turn ended starts a turn of its own, even
// when it was marked steered; one steered into a running turn stays in it.
func TestFoldSteeredAfterTurnEnd(t *testing.T) {
	f := newFolder()
	f.event("prompt", map[string]any{"id": "p1", "text": "ask"})
	f.event("prompt", map[string]any{"id": "p2", "text": "more", "steered": true})
	f.event("turn_end", map[string]any{"stop_reason": "end_turn"})
	f.event("prompt", map[string]any{"id": "p3", "text": "[Paddock team bus] hi", "steered": true})
	var steered []bool
	for _, it := range f.c.items {
		if it.Kind == "user" {
			steered = append(steered, it.Steered)
		}
	}
	if len(steered) != 3 || steered[0] || !steered[1] || steered[2] {
		t.Fatalf("steered flags %v, want [false true false]", steered)
	}
}

// A call open at the end of the record, of an agent that is not working,
// is closed when the conversation is read (live_session.go).
func TestFoldEndTurnToolsClosesOpenCalls(t *testing.T) {
	f := newFolder()
	f.event("prompt", map[string]any{"id": "p1", "text": "ask"})
	f.event("update", map[string]any{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "Read a.go", "kind": "read", "status": "in_progress"}})
	f.event("turn_end", map[string]any{"stop_reason": "end_turn"})
	for _, it := range f.c.items {
		if it.Kind == "tool" && open(it.Tool) {
			t.Errorf("%s still open", it.Tool.Title)
		}
	}
}
