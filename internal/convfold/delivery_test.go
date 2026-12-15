package convfold

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A steered prompt is a user message marked as sent while the agent
// worked; the queue event says when it is paused; ready says whether the
// agent steers.
func TestFoldSteerAndPause(t *testing.T) {
	c := newConversation()
	ev := func(seq int64, kind, data string) {
		c.apply(AgentdEvent{Seq: seq, Time: time.Now(), Kind: kind, Data: json.RawMessage(data)}, func(string) string { return "" })
	}
	ev(1, "ready", `{"steer":true}`)
	if !c.steer {
		t.Error("ready's steer not kept")
	}
	ev(2, "prompt", `{"id":"p1","text":"start"}`)
	ev(3, "update", `{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"working"}}}`)
	ev(4, "prompt", `{"id":"p2","text":"this way","steered":true}`)
	ev(5, "update", `{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":" on it"}}}`)
	var kinds []string
	for _, it := range c.items {
		k := it.Kind
		if it.Steered {
			k += "*"
		}
		kinds = append(kinds, k+":"+it.Text)
	}
	if got := strings.Join(kinds, " | "); got != "user:start | agent:working | user*:this way | agent: on it" {
		t.Fatalf("items: %s", got)
	}
	if !c.busy {
		t.Error("a steered prompt ended the turn")
	}
	ev(6, "queue", `{"queue":[{"id":"q1","text":"one"}],"paused":true}`)
	if !c.paused || len(c.queue) != 1 {
		t.Fatalf("paused=%v queue=%+v", c.paused, c.queue)
	}
	ev(7, "queue", `{"queue":[{"id":"q1","text":"one"}]}`)
	if c.paused {
		t.Error("still paused after a queue event without it")
	}
	ev(8, "queue", `{"queue":[{"id":"q1","text":"one"}],"paused":true}`)
	ev(9, "ready", `{}`)
	if c.paused || c.steer || len(c.queue) != 0 {
		t.Errorf("after a restart: paused=%v steer=%v queue=%+v", c.paused, c.steer, c.queue)
	}
}
