package home

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/grid"
)

// The Overview's grid (SPEC §2): widgets placed on cells, six columns on
// a computer and two on a phone. A click on a widget's title row goes to its page; in
// edit mode widgets jiggle, a − removes one, the corner resizes, and a
// drag moves one, the others making room after the pointer rests 120 ms
// on a new cell (the placement is kit/grid's).

// restFor is how long the pointer rests on a cell before the others move.
const restFor = 120 * time.Millisecond

// clock is the time a drag's rest is measured by (tests set it).
var clock = time.Now

// moveAnim is how widgets glide to their new cells.
var moveAnim = ui.Animation{Duration: 220 * time.Millisecond}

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

// gridState is the grid's state across frames.
type gridState struct {
	editing bool
	drag    *dragState
	// NoJiggle freezes the jiggle (tests and screenshots).
	noJiggle bool
}

func gridStateOf(a *nui.App) *gridState {
	return nui.StateOf(a, "home.grid", func() *gridState { return &gridState{} })
}

// cellW is a column's width in a grid room wide.
func cellW(room float32, cols int) float32 {
	return max(40, (room-gap*float32(cols-1))/float32(cols))
}

// rowUnit is a row's height as the grid last laid it out (0 until then:
// rowH). On a computer the rows fit the window's height (the Overview is
// one screen, no scrolling): stretched up to rowStretch times rowH, shrunk
// down to rowMin in a short window.
var rowUnit float32

const rowStretch = 1.6

// rowMin is how short a row gets before the Overview scrolls after all.
const rowMin = 44

func unit() float32 {
	if rowUnit <= 0 {
		return rowH
	}
	return rowUnit
}

// fitRows is the row height that makes rows rows fill the window under the
// grid's top (about gridTop from the window's top, less the frame's rim).
func fitRows(rows int) float32 {
	const gridTop = 145
	h := nui.WindowHeight()
	if h <= 0 || rows < 1 {
		return rowH
	}
	avail := h - gridTop - nui.InsetPx - 12
	u := (avail+gap-4)/float32(rows) - gap
	return min(max(u, rowMin), rowH*rowStretch)
}

// rect is a placement's box in DIPs.
func rect(pl grid.Placement, cw float32) (x, y, w, h float32) {
	return float32(pl.X) * (cw + gap), float32(pl.Y) * (unit() + gap),
		float32(pl.W)*cw + float32(pl.W-1)*gap, float32(pl.H)*unit() + float32(pl.H-1)*gap
}

// widgetGrid builds the grid of the layout l for the page's device.
func widgetGrid(c *ui.Context, p *nui.Page, w *client.Workspace, st *gridState, l []grid.Placement) {
	cols := colsOf(p.Phone)
	shown := l
	if d := st.drag; d != nil && st.editing {
		shown = d.cur
	}
	rows := max(grid.Rows(shown), 1)
	rowUnit = rowH
	if !p.Phone {
		rowUnit = fitRows(rows)
	}
	box := ui.Box(c).MinWidth(0).Height(float32(rows)*(unit()+gap) - gap + 4)
	room := nui.Room(box, "home.grid", 0)
	cw := cellW(room, cols)
	box.Children(func() {
		if d := st.drag; d != nil && st.editing {
			// Where the dragged widget will land.
			if i := slices.IndexFunc(d.cur, func(o grid.Placement) bool { return o.ID == d.id }); i >= 0 {
				x, y, ww, hh := rect(d.cur[i], cw)
				placeholder(c.Key("ph"), x, y, ww, hh)
			}
		}
		for _, pl := range shown {
			kind, ok := nui.WidgetKindOf(pl.Kind)
			if !ok {
				continue // a newer build's kind: kept, not drawn
			}
			widgetBox(c.Key(pl.ID), p, w, st, kind, pl, l, cw, cols)
		}
	})
	if d := st.drag; d != nil && !d.resize && d.moved {
		// The rest is timed: ask for a frame when it is up.
		c.After(restFor)
	}
}

// placeholder is the soft cell a dragged widget will drop into.
func placeholder(c *ui.Context, x, y, w, h float32) {
	k := nui.Tok(c)
	kit.Panel(c, k.AccentSoft).Absolute().Left(x).Top(y).Size(w, h)
}

// widgetBox is one widget: its card at its cells, and in edit mode its
// jiggle, its − and its corner.
func widgetBox(c *ui.Context, p *nui.Page, w *client.Workspace, st *gridState, kind nui.WidgetKind, pl grid.Placement, l []grid.Placement, cw float32, cols int) {
	x, y, ww, hh := rect(pl, cw)
	d := st.drag
	dragging := d != nil && d.id == pl.ID && st.editing
	card := kit.WidgetCard(c).Absolute()
	// Glide to the place, except the dragged one, which follows the pointer.
	if dragging && !d.resize {
		sx, sy, _, _ := rect(d.start, cw)
		card.Left(sx+d.dx).Top(sy+d.dy).ZIndex(3).Opacity(.92).
			Shadow(0, 14, 36, 0, ui.RGBA(30, 40, 80, .22))
		card.Jump("x", sx+d.dx)
		card.Jump("y", sy+d.dy)
	} else {
		card.Left(card.AnimateTo("x", x, moveAnim)).Top(card.AnimateTo("y", y, moveAnim))
	}
	if dragging && d.resize {
		sx, sy, sw, sh := rect(d.start, cw)
		_ = sx
		_ = sy
		card.Size(max(cw*.7, sw+d.dx), max(70, sh+d.dy)).ZIndex(3)
	} else {
		card.Size(card.AnimateTo("w", ww, moveAnim), card.AnimateTo("h", hh, moveAnim))
	}
	if st.editing && !dragging && !st.noJiggle {
		// The jiggle: a small turn back and forth, each widget out of step.
		phase := float64(len(pl.ID)%5) * .7
		t := card.Loop("jiggle", 280*time.Millisecond, ui.Linear)
		card.Rotate(float32(math.Sin(2*math.Pi*float64(t)+phase)) * .6)
	}
	card.Label(kind.Name())
	if st.editing {
		editInput(c, p, st, card, pl, l, cw, cols)
	}
	card.Children(func() {
		n := 0
		if kind.Count != nil {
			n = kind.Count(w)
		}
		var extra func()
		if kind.Extra != nil {
			extra = func() { kind.Extra(c, p, w, pl.W, pl.H) }
		}
		// Only the title row opens the widget's page (C11); a click
		// anywhere else in it stays on the Overview.
		if title := kit.WidgetHead(c, kind.Icon, kind.Color, kind.Name(), n, pl.W > 1, extra); !st.editing && title.Clicked() {
			p.Go(kind.RouteOf(w))
		}
		body := ui.Column(c).Gap(6).Grow(1).MinHeight(0).MinWidth(0)
		if st.editing {
			// Nothing in it takes a press while arranging: a press anywhere
			// on the card picks it up (IgnoreInput covers what is inside;
			// PassThrough would only let the body itself through).
			body.IgnoreInput(true)
		}
		// It lays out for as many cells of rowH as its height holds, so
		// rows stretched to the window show more of it (0.0.23, E2).
		fit := pl.H
		if pl.H > 1 {
			fit = max(pl.H, int((hh+gap)/(rowH+gap)+.5))
		}
		body.Children(func() { kind.Draw(c, p, w, pl.W, fit) })
		if st.editing {
			editControls(c, p, st, card, pl, l, cw, cols)
		}
	})
}

// editControls are a widget's − (top left) and its resize corner.
func editControls(c *ui.Context, p *nui.Page, st *gridState, card ui.Element, pl grid.Placement, l []grid.Placement, cw float32, cols int) {
	k := nui.Tok(c)
	rm := kit.WidgetRemove(c.Key("rm")).Absolute().Left(4).Top(4).ZIndex(2)
	if rm.Clicked() {
		next := slices.DeleteFunc(slices.Clone(l), func(o grid.Placement) bool { return o.ID == pl.ID })
		save(p, grid.Compact(next))
	}
	// The corner only shows and names itself: the card takes the press
	// there (editInput), as the card resizes under the pointer and a
	// corner of its own would lose the press as it moves.
	corner := ui.Box(c.Key("rz")).Absolute().Right(0).Bottom(0).Size(cornerSize, cornerSize).ZIndex(2).
		PassThrough().Label(nui.T("Drag to resize"))
	corner.Draw(func(pt *ui.Painter, r ui.Rect) {
		x1, y1 := r.X+r.W-6, r.Y+r.H-6
		pt.Line(x1-10, y1, x1, y1-10, 2, k.Text3)
		pt.Line(x1-5, y1, x1, y1-5, 2, k.Text3)
	})
}

// cornerSize is the resize corner's side.
const cornerSize = 22

// inCorner reports whether the pointer is on the card's resize corner.
func inCorner(card ui.Element) bool {
	x, y, over := card.PointerPosition()
	r := card.Bounds()
	return over && x >= r.W-cornerSize && y >= r.H-cornerSize
}

// editInput is a press on a widget: on its corner it resizes it, elsewhere
// it moves it; each step from the snapshot, the layout stored on release,
// the snapshot back on Escape or a cancelled press.
func editInput(c *ui.Context, p *nui.Page, st *gridState, e ui.Element, pl grid.Placement, l []grid.Placement, cw float32, cols int) {
	d := st.drag
	corner := inCorner(e)
	if corner || d != nil && d.id == pl.ID && d.resize {
		e.Cursor(ui.CursorResizeNWSE)
	}
	if e.Pressed() && d == nil {
		st.drag = &dragState{id: pl.ID, resize: corner, snap: grid.Clone(l), cur: grid.Clone(l), start: pl}
		d = st.drag
	}
	if d == nil || d.id != pl.ID {
		return
	}
	// Held, not Pressed: Pressed ends as the pointer leaves the card,
	// which a resize does at once (the card grows after the pointer).
	dx, dy, held := e.Dragged()
	if held && (dx != 0 || dy != 0) {
		d.dx += dx
		d.dy += dy
		d.moved = d.moved || math.Hypot(float64(d.dx), float64(d.dy)) > 4
	}
	if d.moved {
		stepDrag(d, cw, cols, clock())
	}
	if c.Shortcut(0, ui.KeyEscape) || e.PressCanceled() {
		st.drag = nil
		return
	}
	if !held {
		if d.moved {
			// Let go: the cell under the pointer is taken at once.
			d.wantAt = time.Time{}
			stepDrag(d, cw, cols, clock())
			save(p, d.cur)
		}
		st.drag = nil
	}
}

// stepDrag takes the cell (or size) under the pointer once it has rested
// there restFor; a resize takes its size at once.
func stepDrag(d *dragState, cw float32, cols int, now time.Time) {
	var want [4]int
	if d.resize {
		w := int(math.Round(float64(float32(d.start.W) + d.dx/(cw+gap))))
		h := int(math.Round(float64(float32(d.start.H) + d.dy/(unit()+gap))))
		_, _, w, h = grid.Clamp(d.start.X, d.start.Y, w, h, cols-d.start.X)
		want = [4]int{d.start.X, d.start.Y, w, h}
	} else {
		sx, sy, _, _ := rect(d.start, cw)
		gx := int(math.Round(float64((sx + d.dx) / (cw + gap))))
		gy := int(math.Round(float64((sy + d.dy) / (unit() + gap))))
		x, y, _, _ := grid.Clamp(gx, gy, d.start.W, d.start.H, cols)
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
	phone := p.Phone
	l = grid.Clone(l)
	p.App.SaveSettings(func(s *nui.Settings) { withLayout(s, phone, l) })
}

// sizeLabel is "w×h".
func sizeLabel(w, h int) string { return fmt.Sprintf("%d×%d", w, h) }
