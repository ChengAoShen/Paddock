package session

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// grown is an App on a conversation of the test's: get gives its items,
// read again by a.Reload.
func grown(t *testing.T, phone, busy bool, get func() []client.Item) (*nui.App, *sample.Mock) {
	t.Helper()
	return newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy, d.Items = busy, append([]client.Item(nil), get()...)
			d.Agent.Status = client.StatusIdle
			if busy {
				d.Agent.Status = client.StatusRunning
			}
		}}
	}, "/session/a-docs", phone)
}

// talk is n turns of a message and a reply a few lines long.
func talk(n int) []client.Item {
	var items []client.Item
	at := time.Now().Add(-time.Duration(n) * time.Minute)
	for i := range n {
		at = at.Add(time.Minute)
		items = append(items,
			client.Item{ID: fmt.Sprintf("u%d", i), Kind: "user", Time: at, Text: fmt.Sprintf("Question %d", i)},
			client.Item{ID: fmt.Sprintf("a%d", i), Kind: "agent", Time: at.Add(20 * time.Second), Text: fmt.Sprintf("Answer %d\n\nIt takes **two** paragraphs, with `code` in one of them.", i)})
	}
	return items
}

// A conversation of thousands of items makes the rows near the window, as
// one of a few dozen does, on a desktop and a phone.
func TestOnlyRowsInViewAreMade(t *testing.T) {
	for _, phone := range []bool{false, true} {
		made := func(n int) int {
			items := talk(n)
			a, _ := grown(t, phone, false, func() []client.Item { return items })
			var tt *ui.Tester
			if phone {
				tt = phoneWin(t, a, "a-docs")
			} else {
				tt = win(t, a, 1440, 900)
			}
			tt.Advance(time.Second)
			if !tt.HasText(fmt.Sprintf("Question %d", n-1)) {
				t.Fatalf("phone=%v: not at the end: %q", phone, tt.Texts())
			}
			if tt.HasText("Question 0") {
				t.Errorf("phone=%v, %d turns: the first message is made", phone, n)
			}
			return tt.Stats().Made
		}
		few, many := made(40), made(2500)
		if many > few+few/10 {
			t.Errorf("phone=%v: 5000 items make %d elements, 80 make %d", phone, many, few)
		}
	}
}

// A reply that streams in updates its own row: nothing else is made or
// painted anew, however long the conversation is.
func TestStreamedChunkUpdatesItsRow(t *testing.T) {
	items := append(talk(1500), client.Item{ID: "u-now", Kind: "user", Time: time.Now(), Text: "go on"},
		client.Item{ID: "a-now", Kind: "agent", Time: time.Now(), Text: "It starts"})
	a, _ := grown(t, false, true, func() []client.Item { return items })
	tt := win(t, a, 1440, 900)
	tt.Advance(3 * time.Second)
	chunk := func(s string) {
		last := &items[len(items)-1]
		last.Text += s
		a.Reload("session:a-docs")
		tt.Frame()
		tt.Frame()
	}
	chunk(" with a word")
	n, before := len(tt.Remakes()), tt.Stats()
	const chunks = 20
	for i := range chunks {
		chunk(fmt.Sprintf(" and word %d", i))
	}
	now := tt.Stats()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "word 18") || !showing(t, a, "a-docs").list.AtEnd() {
		t.Fatalf("the reply does not grow at the end: %q", tt.Texts())
	}
	for _, r := range tt.Remakes()[n:] {
		if r.Remade() && !strings.Contains(r.At, "markdown") {
			t.Errorf("%s made %d elements anew (%s)", r.At, r.Made, r.Cause)
		}
	}
	if made := (now.Made - before.Made) / chunks; made > 12 {
		t.Errorf("a chunk makes %d elements", made)
	}
	if painted := (now.Painted - before.Painted) / chunks; painted > 150 { // two frames, with the rows it moves
		t.Errorf("a chunk paints %d elements", painted)
	}
}

// A conversation where nothing happens draws nothing, nor when it is read
// again with nothing new.
func TestIdleConversationDrawsNothing(t *testing.T) {
	items := talk(200)
	for _, phone := range []bool{false, true} {
		a, _ := grown(t, phone, false, func() []client.Item { return items })
		w, h, view := float32(1440), float32(900), a.View
		if phone {
			w, h, view = 402, 874, a.PhoneView("/session/a-docs")
		}
		tt := window(t, view, w, h, ui.TesterOptions{ReduceMotion: true}) // the sidebar's rings stand still
		tt.Advance(30 * time.Second)
		before := tt.Stats()
		tt.Advance(10 * time.Second)
		if n := tt.Stats().Frames - before.Frames; n > 0 {
			t.Errorf("phone=%v: %d frames in 10 idle seconds", phone, n)
		}
		for range 5 {
			a.Reload("session:a-docs")
			tt.Frame()
		}
		if n := tt.Stats(); n.Made != before.Made || n.Painted != before.Painted {
			t.Errorf("phone=%v: 5 reads with nothing new made %d elements and painted %d", phone, n.Made-before.Made, n.Painted-before.Painted)
		}
	}
}
