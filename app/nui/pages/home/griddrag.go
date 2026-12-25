package home

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/kit/grid"
)

// restFor is how long the pointer rests on a cell before the others move.
const restFor = 120 * time.Millisecond

// cornerSize is the resize corner's side.
const cornerSize = 22

// dragState is a drag or resize in progress.
type dragState struct {
	id     string
	resize bool
	snap   []grid.Placement // the layout as the drag began
	cur    []grid.Placement // what Arrange gave for the last cell taken
	start  grid.Placement   // the widget as the drag began
	dx, dy float32          // how far the pointer went
	moved  bool
	// want is the cell (or size) under the pointer, since when.
	want   [4]int
	wantAt time.Time
}

// pick is a press on widget id's card in edit mode: on its corner it
// resizes it, elsewhere it moves it; each step from the snapshot, the
// layout stored on release, the snapshot back on Escape or a cancelled
// press. corner follows whether the pointer is on the corner.
func (g *gridView) pick(card ui.Element, id string, corner *ui.Signal[bool]) {
	c, st := ui.Current(), g.st
	var from ui.Point
	on := func(x, y float32) bool {
		b := card.LayoutBounds()
		return x >= b.W-cornerSize && y >= b.H-cornerSize
	}
	step := func(d *dragState, now time.Time) {
		stepDrag(d, g.size.Get(), g.cols, now)
		st.drag.Set(d)
	}
	card.OnPointerMove(func(x, y float32) { corner.Set(on(x, y)) }).OnPointer(func(e ui.PointerEvent) {
		d := st.drag.Peek()
		switch {
		case !st.editing.Peek():
		case e.Kind == ui.PointerPress && e.Button == 0 && d == nil:
			l := g.layout.Get()
			start, ok := find(l, id)
			if !ok {
				return
			}
			from = e.Window
			st.drag.Set(&dragState{id: id, resize: on(e.X, e.Y), snap: grid.Clone(l), cur: grid.Clone(l), start: start})
		case d == nil || d.id != id:
		case e.Kind == ui.PointerMove:
			d.dx, d.dy = e.Window.X-from.X, e.Window.Y-from.Y
			d.moved = d.moved || math.Hypot(float64(d.dx), float64(d.dy)) > 4
			if d.moved {
				step(d, c.Now())
				if !d.resize {
					// The rest is timed: the cell is taken when it is up.
					c.After(restFor, func() {
						if st.drag.Peek() == d {
							step(d, c.Now())
						}
					})
				}
			}
		default:
			if e.Kind == ui.PointerRelease && d.moved {
				// Let go: the cell under the pointer is taken at once.
				d.wantAt = time.Time{}
				stepDrag(d, g.size.Get(), g.cols, c.Now())
				save(g.p, d.cur)
			}
			st.drag.Set(nil)
		}
	})
}

// stepDrag takes the cell (or size) under the pointer once it has rested
// there restFor; a resize takes its size at once.
func stepDrag(d *dragState, c cells, cols int, now time.Time) {
	round := func(v float32) int { return int(math.Round(float64(v))) }
	var want [4]int
	if d.resize {
		_, _, w, h := grid.Clamp(d.start.X, d.start.Y, round(float32(d.start.W)+d.dx/(c.w+gap)), round(float32(d.start.H)+d.dy/(c.h+gap)), cols-d.start.X)
		want = [4]int{d.start.X, d.start.Y, w, h}
	} else {
		r := c.rect(d.start)
		x, y, _, _ := grid.Clamp(round((r.X+d.dx)/(c.w+gap)), round((r.Y+d.dy)/(c.h+gap)), d.start.W, d.start.H, cols)
		want = [4]int{x, y, d.start.W, d.start.H}
	}
	if want != d.want {
		d.want, d.wantAt = want, now
		if !d.resize {
			return
		}
	}
	if !d.resize && !d.wantAt.IsZero() && now.Sub(d.wantAt) < restFor {
		return
	}
	d.cur = grid.Arrange(d.snap, d.id, want[0], want[1], want[2], want[3], cols)
}

// save stores the page's side of the layout.
func save(p *nui.Page, l []grid.Placement) {
	l = grid.Clone(l)
	p.App.SaveSettings(func(s *nui.Settings) { withLayout(s, p.Phone, l) })
}
