package sample

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
)

// A message sent while the mock's agent works waits in the queue, can be
// taken back, and goes when the turn ends.
func TestMockQueue(t *testing.T) {
	m := New(false)
	defer m.Close()
	m.delay = 150 * time.Millisecond
	ctx := context.Background()
	for _, text := range []string{"first", "second", "third"} {
		if err := m.Prompt(ctx, "a-backend", client.PromptInput{Text: text}); err != nil {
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
