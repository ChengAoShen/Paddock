package session

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A message sent while the agent works shows as queued, and can be taken
// back, or taken back into the composer.
func TestQueuedMessage(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	m.SetTurnTime(time.Hour) // the first turn runs all through: what follows waits
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	send := func(s string) {
		t.Helper()
		if err := tt.Click("Send a message"); err != nil {
			t.Fatal(err)
		}
		tt.Type(s)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
	}
	send("first thing")
	send("second thing")
	d := detail(t, m, "a-backend")
	if len(d.Queue) != 1 || d.Queue[0].Text != "second thing" {
		t.Fatalf("queue %+v", d.Queue)
	}
	tt.Frame()
	if !tt.HasText("Queued") || !tt.HasText("second thing") {
		t.Fatalf("queued message not shown: %q", tt.Texts())
	}
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d = detail(t, m, "a-backend"); len(d.Queue) != 0 {
		t.Fatalf("not removed: %+v", d.Queue)
	}
	if tt.HasText("Queued") {
		t.Errorf("removed message still shown: %q", tt.Texts())
	}
	// Edit takes it back into the draft.
	send("third thing")
	tt.Frame()
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st := pageStateOf(a).states["a-backend"]; st.comp.text.Peek() != "third thing" {
		t.Errorf("draft %q", st.comp.text.Peek())
	}
	if d = detail(t, m, "a-backend"); len(d.Queue) != 0 {
		t.Fatalf("edited message still queued: %+v", d.Queue)
	}
}

// A note of Paddock's waiting in the queue is labelled as Paddock's and
// cannot be edited as the person's own words; the person's line stays
// theirs.
func TestQueuedPaddockNoteIsNotThePersons(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	for _, s := range []string{"first thing", "[Paddock team] You have a new message."} {
		if err := m.Prompt(t.Context(), "a-backend", client.PromptInput{Text: s}); err != nil {
			t.Fatal(err)
		}
	}
	a.Reload("session:a-backend")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("From Paddock · You have a new message.") {
		t.Fatalf("note not labelled: %q", tt.Texts())
	}
	if tt.HasText("[Paddock team] You have a new message.") || slices.Contains(menuTexts(tt), "Edit") {
		t.Fatalf("note shown as the person's message: %q", tt.Texts())
	}
}
