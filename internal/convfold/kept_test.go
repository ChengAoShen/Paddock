package convfold

import (
	"encoding/json"
	"testing"
)

// The messages a failed start keeps are told after its error status, which
// clears the queue: they show, paused; and the line on a slow start warns,
// in the reader's language.
func TestKeptQueueAfterFailedStart(t *testing.T) {
	c := New(func(s string) string {
		if z, ok := ZhText[s]; ok {
			return z
		}
		return s
	})
	const slow = "Still starting. A system prompt may be waiting on the screen of the Mac this runs on: click Allow there, over Screen Sharing if you are away"
	note, _ := json.Marshal(map[string]string{"note": "slow_start", "message": slow})
	for i, e := range []AgentdEvent{{Kind: "queue", Data: json.RawMessage(`{"queue":[{"id":"p1","text":"hi"}]}`)}, {Kind: "notice", Data: note},
		{Kind: "status", Data: json.RawMessage(`{"status":"error"}`)}, {Kind: "queue", Data: json.RawMessage(`{"queue":[{"id":"p1","text":"hi"}],"paused":true}`)}} {
		e.Seq = int64(i + 1)
		c.apply(e, noURL)
	}
	v := c.View()
	if len(v.Queue) != 1 || !v.Paused || v.Busy {
		t.Errorf("queue %+v paused %v busy %v", v.Queue, v.Paused, v.Busy)
	}
	if len(v.Items) == 0 || v.Items[0].Note == nil || v.Items[0].Note.Severity != "warning" || v.Items[0].Text != ZhText[slow] || ZhText[slow] == "" {
		t.Errorf("items %+v", v.Items)
	}
}
