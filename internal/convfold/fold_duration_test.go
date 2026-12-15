package convfold

import (
	"encoding/json"
	"testing"
	"time"
)

// A tool card's duration is the time from its call to the update that
// finishes it.
func TestToolDuration(t *testing.T) {
	c := newConversation()
	t0 := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	ev := func(seq int64, at time.Duration, raw string) AgentdEvent {
		return AgentdEvent{Seq: seq, Kind: "update", Time: t0.Add(at), Data: json.RawMessage(`{"update":` + raw + `}`)}
	}
	url := func(string) string { return "" }
	c.apply(ev(1, 0, `{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Run tests","kind":"execute","status":"in_progress"}`), url)
	c.apply(ev(2, 3*time.Second, `{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"in_progress"}`), url)
	if got := c.items[0].Duration; got != 0 {
		t.Errorf("a running call has a duration: %v", got)
	}
	c.apply(ev(3, 4500*time.Millisecond, `{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed"}`), url)
	if got := c.items[0].Duration; got != 4.5 {
		t.Errorf("duration %v, want 4.5", got)
	}
}
