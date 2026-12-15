package convfold

import (
	"encoding/json"
	"testing"
	"time"
)

// A queue event replaces the queue; a restarted agent and a stopped one
// have none.
func TestFoldQueue(t *testing.T) {
	c := newConversation()
	ev := func(seq int64, kind, data string) {
		c.apply(AgentdEvent{Seq: seq, Time: time.Now(), Kind: kind, Data: json.RawMessage(data)}, nil)
	}
	ev(1, "queue", `{"queue":[{"id":"q1","text":"one","time":"2026-12-07T12:00:00Z"},{"id":"q2","text":"two","files":1,"time":"2026-12-07T12:00:01Z"}]}`)
	if len(c.queue) != 2 || c.queue[0].ID != "q1" || c.queue[1].Text != "two" || c.queue[1].Files != 1 {
		t.Fatalf("queue %+v", c.queue)
	}
	ev(2, "queue", `{"queue":[{"id":"q2","text":"two"}]}`)
	if len(c.queue) != 1 || c.queue[0].ID != "q2" {
		t.Fatalf("after a pop: %+v", c.queue)
	}
	ev(3, "queue", `{"queue":null}`)
	if len(c.queue) != 0 {
		t.Fatalf("emptied: %+v", c.queue)
	}
	ev(4, "queue", `{"queue":[{"id":"q3","text":"three"}]}`)
	ev(5, "status", `{"status":"stopped"}`)
	if len(c.queue) != 0 {
		t.Fatalf("stopped: %+v", c.queue)
	}
	ev(6, "queue", `{"queue":[{"id":"q4","text":"four"}]}`)
	ev(7, "ready", `{}`)
	if len(c.queue) != 0 {
		t.Fatalf("ready: %+v", c.queue)
	}
}
