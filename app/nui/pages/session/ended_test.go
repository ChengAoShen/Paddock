package session

import (
	"testing"

	"paddock/app/client"
)

// A call that never told its end and is over all the same (its turn ended,
// a background agent's) has a neutral dot, not the orange "waiting" one,
// and folds into the run of steps; one still running does neither.
func TestEndedCallFolds(t *testing.T) {
	ended := &client.ToolCall{ID: "a", Kind: "execute", Status: "completed", Ended: "turn"}
	if got := callState(ended); got != "ended" {
		t.Errorf("callState(ended) = %q", got)
	}
	if got := callState(&client.ToolCall{Status: "pending"}); got != "waiting" {
		t.Errorf("callState(pending) = %q", got)
	}
	if got := callState(&client.ToolCall{Status: "completed"}); got != "done" {
		t.Errorf("callState(completed) = %q", got)
	}
	items := []client.Item{}
	for _, id := range []string{"a", "b", "c"} {
		tc := *ended
		tc.ID = id
		items = append(items, client.Item{ID: id, Kind: "tool", Tool: &tc})
	}
	if j, ok := stepRunAt(items, 0, nil, false); !ok || j != 3 {
		t.Errorf("ended calls: run to %d, folds %v; want 3 folded", j, ok)
	}
	items[2].Tool = &client.ToolCall{ID: "c", Kind: "execute", Status: "pending"}
	if _, ok := stepRunAt(items, 0, nil, true); ok {
		t.Error("a run of two ended calls and a running one folded")
	}
}
