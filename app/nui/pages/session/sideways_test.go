package session

import (
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A sideways scroll over a wide code block scrolls the block: the window
// no longer takes every sideways scroll before what is under the pointer.
func TestCodeBlockScrollsSideways(t *testing.T) {
	long := "x := []string{" + strings.Repeat(`"a long line that goes on", `, 12) + "}"
	a, _ := newAppOn(t, func(m *client.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy = false
			d.Items = []client.Item{
				{ID: "u1", Kind: "user", Time: time.Now().Add(-time.Minute), Text: "Show me"},
				{ID: "a1", Kind: "agent", Time: time.Now().Add(-50 * time.Second), Text: "Here:\n\n```go\n" + long + "\n```\n"},
			}
		}}
	}, "/session/a-docs", false)
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	r, ok := tt.Find("Here:")
	if !ok {
		t.Fatalf("no reply: %q", tt.Texts())
	}
	// The code block is under the reply's first line.
	x, y := r.X+200, r.Y+r.H+50
	tt.Move(x, y) // hovering changes the picture too: before it is taken
	frames(tt, 3)
	before := snapshot(tt.Image())
	tt.Scroll(x, y, 300, 0)
	frames(tt, 3)
	if snapshot(tt.Image()) == before {
		t.Fatal("a sideways scroll over the code block moved nothing")
	}
}

func snapshot(img *image.RGBA) string { return string(img.Pix) }
