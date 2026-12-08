package client

import (
	"context"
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

// A message sent while the mock's agent works waits in the queue, can be
// taken back, and goes when the turn ends.
func TestMockQueue(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	m.delay = 150 * time.Millisecond
	ctx := context.Background()
	for _, text := range []string{"first", "second", "third"} {
		if err := m.Prompt(ctx, "a-backend", PromptInput{Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	d, _ := m.Session(ctx, "a-backend")
	if len(d.Queue) != 2 || d.Queue[0].Text != "second" || d.Queue[1].Text != "third" {
		t.Fatalf("queue %+v", d.Queue)
	}
	if d.Items[len(d.Items)-1].Text != "first" {
		t.Fatalf("a queued message shows in the conversation: %+v", d.Items[len(d.Items)-1])
	}
	if err := m.Unqueue(ctx, "a-backend", "nope"); err == nil {
		t.Error("removed a message that is not queued")
	}
	if err := m.Unqueue(ctx, "a-backend", d.Queue[0].ID); err != nil {
		t.Fatal(err)
	}
	d, _ = m.Session(ctx, "a-backend")
	if len(d.Queue) != 1 || d.Queue[0].Text != "third" {
		t.Fatalf("after removal: %+v", d.Queue)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		d, _ = m.Session(ctx, "a-backend")
		sent := 0
		for _, it := range d.Items {
			if it.Kind == "user" && (it.Text == "third" || it.Text == "second") {
				sent++
			}
		}
		if len(d.Queue) == 0 && sent == 1 && d.Items[len(d.Items)-1].Kind == "agent" && !d.Busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the queue did not drain: %+v busy=%v", d.Queue, d.Busy)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
