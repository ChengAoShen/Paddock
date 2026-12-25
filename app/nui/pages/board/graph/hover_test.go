package graph

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui/nuitest"
)

// One hover card at a time: over a part of a card with a tooltip of its own
// (the machine's name) only that shows, not the agent's card too; back on
// the card, the agent's comes again.
func TestGraphOneHoverCard(t *testing.T) {
	a := newApp(t, "")
	tt, g := open(t, a, 1440, 900)
	const id = "a-frontend"
	centre(t, tt, g, id, 1)
	rest := func(p ui.Point) {
		tt.MoveTo(p)
		frames(tt, 60, 20*time.Millisecond)
	}
	card := g.s.rows[id].Bounds()
	plain := ui.Point{X: card.X + 40, Y: card.Y + card.H - 30}
	both := func(what string, hover string, tipped int) {
		t.Helper()
		if g.s.hover.Peek() != hover || g.s.tipped != tipped {
			t.Errorf("%s: hover card of %q (want %q), %d tooltips under the pointer (want %d)", what, g.s.hover.Peek(), hover, g.s.tipped, tipped)
		}
	}
	rest(plain)
	both("on the card", id, 0)
	nuitest.Want(t, tt, "Now")
	var machine ui.Rect
	for _, x := range tt.AccessAll() {
		if b := x.Bounds; x.Name == "Studio Mac" && b.X >= card.X && b.X+b.W <= card.X+card.W && b.Y >= card.Y && b.Y+b.H <= card.Y+card.H {
			machine = b
		}
	}
	if machine.W == 0 {
		t.Fatal("no machine on the card")
	}
	rest(mid(machine))
	both("on the machine", "", 1)
	rest(plain)
	both("back on the card", id, 0)
	rest(ui.Point{X: machine.X + 3, Y: mid(machine).Y})
	both("on the machine again", "", 1)
	rest(ui.Point{X: 5, Y: 5})
	both("off it all", "", 0)
}
