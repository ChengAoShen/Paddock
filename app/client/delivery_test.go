package client

import (
	"context"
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

func mockTexts(d *SessionDetail) string {
	var out []string
	for _, q := range d.Queue {
		out = append(out, q.Text)
	}
	return strings.Join(out, ",")
}

// lastUser is the last user message of the conversation.
func lastUser(d *SessionDetail) Item {
	for i := len(d.Items) - 1; i >= 0; i-- {
		if d.Items[i].Kind == "user" {
			return d.Items[i]
		}
	}
	return Item{}
}

// The mock's three deliveries: a steered message is in the conversation
// at once, marked; stop-and-send ends the turn and keeps the queue.
func TestMockDeliveries(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	m.delay = time.Hour // turns end only when stopped
	ctx := context.Background()
	const id = "a-backend" // Codex: steers
	send := func(text, how string) {
		t.Helper()
		if err := m.Prompt(ctx, id, PromptInput{Text: text, Delivery: how}); err != nil {
			t.Fatal(err)
		}
	}
	send("first", "")
	send("queued", DeliverQueue)
	send("steered", DeliverSteer)
	d, _ := m.Session(ctx, id)
	if !d.Steer {
		t.Fatal("the mock's Codex does not steer")
	}
	if u := lastUser(d); u.Text != "steered" || !u.Steered {
		t.Fatalf("steered message not in the conversation, marked: %+v", u)
	}
	if mockTexts(d) != "queued" || !d.Busy {
		t.Fatalf("queue %q busy=%v", mockTexts(d), d.Busy)
	}
	send("urgent", DeliverInterrupt)
	d, _ = m.Session(ctx, id)
	if u := lastUser(d); u.Text != "urgent" || u.Steered {
		t.Fatalf("stop and send: last user message %+v", u)
	}
	if mockTexts(d) != "queued" || !d.Busy || d.QueuePaused {
		t.Fatalf("after stop and send: queue %q busy=%v paused=%v", mockTexts(d), d.Busy, d.QueuePaused)
	}
	// An agent that cannot steer runs a steered message next instead.
	const other = "a-frontend"
	for _, in := range []PromptInput{{Text: "go"}, {Text: "later"}, {Text: "sooner", Delivery: DeliverSteer}} {
		if err := m.Prompt(ctx, other, in); err != nil {
			t.Fatal(err)
		}
	}
	d, _ = m.Session(ctx, other)
	if d.Steer || mockTexts(d) != "sooner,later" {
		t.Fatalf("steer=%v queue %q", d.Steer, mockTexts(d))
	}
}

// Stop keeps the mock's queue, paused; Resume, Send now and the next
// message let it go on; waiting messages reorder.
func TestMockPausedQueue(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	m.delay = time.Hour
	ctx := context.Background()
	const id = "a-backend"
	for _, text := range []string{"first", "a", "b", "c"} {
		if err := m.Prompt(ctx, id, PromptInput{Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	d, _ := m.Session(ctx, id)
	if err := m.MoveQueued(ctx, id, d.Queue[2].ID, 0); err != nil {
		t.Fatal(err)
	}
	if d, _ = m.Session(ctx, id); mockTexts(d) != "c,a,b" {
		t.Fatalf("after moving c first: %q", mockTexts(d))
	}
	if err := m.MoveQueued(ctx, id, d.Queue[0].ID, 9); err != nil {
		t.Fatal(err)
	}
	if d, _ = m.Session(ctx, id); mockTexts(d) != "a,b,c" {
		t.Fatalf("after moving c last: %q", mockTexts(d))
	}
	if err := m.Control(ctx, id, "cancel"); err != nil {
		t.Fatal(err)
	}
	d, _ = m.Session(ctx, id)
	if !d.QueuePaused || mockTexts(d) != "a,b,c" || d.Busy {
		t.Fatalf("after Stop: paused=%v queue %q busy=%v", d.QueuePaused, mockTexts(d), d.Busy)
	}
	// Send now on a paused queue: b runs, the rest follows when it ends.
	if err := m.SendQueued(ctx, id, d.Queue[1].ID, ""); err != nil {
		t.Fatal(err)
	}
	d, _ = m.Session(ctx, id)
	if u := lastUser(d); u.Text != "b" || d.QueuePaused || mockTexts(d) != "a,c" || !d.Busy {
		t.Fatalf("send now: last %q paused=%v queue %q busy=%v", u.Text, d.QueuePaused, mockTexts(d), d.Busy)
	}
	// Send now while it works: steered in.
	if err := m.SendQueued(ctx, id, d.Queue[0].ID, ""); err != nil {
		t.Fatal(err)
	}
	d, _ = m.Session(ctx, id)
	if u := lastUser(d); u.Text != "a" || !u.Steered || mockTexts(d) != "c" {
		t.Fatalf("send now while working: %+v queue %q", u, mockTexts(d))
	}
	// Stop again, then Resume.
	if err := m.Control(ctx, id, "cancel"); err != nil {
		t.Fatal(err)
	}
	if d, _ = m.Session(ctx, id); !d.QueuePaused {
		t.Fatal("not paused")
	}
	if err := m.ResumeQueue(ctx, id); err != nil {
		t.Fatal(err)
	}
	d, _ = m.Session(ctx, id)
	if u := lastUser(d); u.Text != "c" || d.QueuePaused || len(d.Queue) != 0 || !d.Busy {
		t.Fatalf("resume: last %q paused=%v queue %q", u.Text, d.QueuePaused, mockTexts(d))
	}
	// A message sent to a paused queue runs first.
	if err := m.Prompt(ctx, id, PromptInput{Text: "held"}); err != nil {
		t.Fatal(err)
	}
	_ = m.Control(ctx, id, "cancel")
	if err := m.Prompt(ctx, id, PromptInput{Text: "instead"}); err != nil {
		t.Fatal(err)
	}
	d, _ = m.Session(ctx, id)
	if u := lastUser(d); u.Text != "instead" || d.QueuePaused || mockTexts(d) != "held" {
		t.Fatalf("send after Stop: last %q paused=%v queue %q", u.Text, d.QueuePaused, mockTexts(d))
	}
}
