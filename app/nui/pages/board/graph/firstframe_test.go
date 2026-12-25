package graph

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The first frame the board paints has its cards, where they stay: nothing
// waits for a second frame, which a window the system thinks out of sight
// does not get.
func TestGraphFirstFrameHasTheCards(t *testing.T) {
	a := newApp(t, "")
	a.Go("/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	for range 5 {
		tt.Frame()
	}
	a.Go("/board")
	tt.Frame()
	g := pageStateOf(a).last
	if g == nil || len(g.s.rows) == 0 {
		t.Fatal("no card made by the first frame")
	}
	shown := func() image.RGBA {
		m := *tt.Image()
		m.Pix = append([]byte(nil), m.Pix...)
		return m
	}
	first := shown()
	r := g.root.Bounds()
	for range 5 {
		tt.Frame()
	}
	later := shown()
	differ, all := 0, 0
	for y := int(r.Y) + 90; y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			p, q := first.RGBAAt(x, y), later.RGBAAt(x, y)
			all++
			if d := int(p.R) - int(q.R); d > 16 || d < -16 {
				differ++
			}
		}
	}
	if differ*200 > all {
		t.Errorf("%d of %d points of the first frame changed after it", differ, all)
	}
}
