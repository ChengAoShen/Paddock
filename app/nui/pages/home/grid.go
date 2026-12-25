package home

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/grid"
)

// The Overview's grid (SPEC §2): widgets placed on cells, six columns on
// a computer and two on a phone. A click on a widget's title row goes to
// its page; in edit mode widgets jiggle, a − removes one, the corner
// resizes, and a drag moves one, the others making room after the pointer
// rests 120 ms on a new cell (griddrag.go; the placement is kit/grid's).

// moveAnim is how widgets glide to their new cells.
var moveAnim = ui.Animation{Duration: 220 * time.Millisecond}

// gridState is the grid's, kept while the app runs.
type gridState struct {
	editing *ui.Signal[bool]
	drag    *ui.Signal[*dragState] // the drag or resize in progress, changed in place
	// noJiggle freezes the jiggle (tests and screenshots).
	noJiggle bool
}

func gridStateOf(a *nui.App) *gridState {
	return nui.StateOf(a, "home.grid", func() *gridState {
		return &gridState{editing: ui.NewSignal(false), drag: ui.NewSignalFunc[*dragState](nil, nil)}
	})
}

// cells are a grid's measures: how wide a column is, and how high a row.
type cells struct{ w, h float32 }

// cellW is a column's width in a grid room wide.
func cellW(room float32, cols int) float32 {
	return max(40, (room-gap*float32(cols-1))/float32(cols))
}

const rowStretch = 1.6

// rowMin is how short a row gets before the Overview scrolls after all.
const rowMin = 44

// fitRows is the row height that makes rows rows fill a window h high under
// the grid's top (about gridTop from the window's top, less the frame's
// rim): on a computer the Overview is one screen, no scrolling. Stretched
// up to rowStretch times rowH, shrunk down to rowMin in a short window.
func fitRows(rows int, h float32) float32 {
	const gridTop = 145
	if h <= 0 || rows < 1 {
		return rowH
	}
	avail := h - gridTop - nui.InsetPx - 12
	u := (avail+gap-4)/float32(rows) - gap
	return min(max(u, rowMin), rowH*rowStretch)
}

// phoneRowH is a row's height on a phone: rows of them fill what the bars
// leave of its window, h, between a height every widget's words fit in and
// a little more.
func phoneRowH(rows int, h float32) float32 {
	const around = 8 + 24 + 4 // the page's, over and under the grid
	return min(max((h-around+gap)/float32(rows)-gap, 98), 108)
}

// rect is a placement's box in DIPs.
func (c cells) rect(pl grid.Placement) ui.Rect {
	return ui.Rect{X: float32(pl.X) * (c.w + gap), Y: float32(pl.Y) * (c.h + gap),
		W: float32(pl.W)*c.w + float32(pl.W-1)*gap, H: float32(pl.H)*c.h + float32(pl.H-1)*gap}
}

// gridView is the grid shown.
type gridView struct {
	p      *nui.Page
	st     *gridState
	cols   int
	layout *ui.Memo[[]grid.Placement] // as stored
	shown  *ui.Memo[[]grid.Placement] // with the drag in progress
	size   *ui.Memo[cells]
}

// dragging is the drag in progress, in edit mode.
func (g *gridView) dragging() *dragState {
	if !g.st.editing.Get() {
		return nil
	}
	return g.st.drag.Get()
}

// find is widget id's place in l.
func find(l []grid.Placement, id string) (grid.Placement, bool) {
	i := slices.IndexFunc(l, func(o grid.Placement) bool { return o.ID == id })
	if i < 0 {
		return grid.Placement{}, false
	}
	return l[i], true
}

// widgetGrid builds the grid of the layout stored for the page's device.
func widgetGrid(p *nui.Page, st *gridState) {
	g := &gridView{p: p, st: st, cols: colsOf(p.Phone)}
	g.layout = ui.NewMemoFunc(func() []grid.Placement { return layoutOf(p.App.Settings(), p.Phone) }, slices.Equal)
	g.shown = ui.NewMemoFunc(func() []grid.Placement {
		if d := g.dragging(); d != nil {
			return grid.Clone(d.cur)
		}
		return g.layout.Get()
	}, slices.Equal)
	box := ui.Box().Style(style.MinWidth(0))
	room := p.Room(box, 0)
	rows := func() int { return max(grid.Rows(g.shown.Get()), 1) }
	safe := ui.Current().SafeArea()
	g.size = ui.NewMemo(func() cells {
		c := cells{cellW(room(), g.cols), rowH}
		if p.Phone {
			in := safe.Get()
			c.h = phoneRowH(rows(), p.WindowHeight()-in.Top-in.Bottom)
		} else {
			c.h = fitRows(rows(), p.WindowHeight())
		}
		return c
	})
	box.Style(style.Height(func() float32 { return float32(rows())*(g.size.Get().h+gap) - gap + 4 }))
	box.Children(func() {
		// Where the dragged widget will land.
		target := func() ui.Rect {
			if d := g.dragging(); d != nil {
				if pl, ok := find(d.cur, d.id); ok {
					return g.size.Get().rect(pl)
				}
			}
			return ui.Rect{}
		}
		ui.Show(func() bool { return target().W > 0 }, func() {
			kit.Panel(nui.Tok().AccentSoft).Style(style.Position(style.Absolute), style.Left(func() float32 { return target().X }), style.Top(func() float32 { return target().Y }),
				style.Width(func() float32 { return target().W }), style.Height(func() float32 { return target().H }))
		})
		type key struct{ id, kind string }
		ui.For(func() []key {
			var keys []key
			for _, pl := range g.shown.Get() {
				if _, ok := nui.WidgetKindOf(pl.Kind); ok { // a newer build's kind: kept, not drawn
					keys = append(keys, key{pl.ID, pl.Kind})
				}
			}
			slices.SortFunc(keys, func(a, b key) int { // kept in their order as a drag moves them
				if a.id < b.id {
					return -1
				}
				return 1
			})
			return keys
		}, func(k key) string { return k.id }, func(k key) {
			kind, _ := nui.WidgetKindOf(k.kind)
			g.card(kind, k.id)
		})
		ui.Show(func() bool { return g.dragging() != nil }, func() { ui.Shortcut(0, ui.KeyEscape, func() { st.drag.Set(nil) }) })
	})
}

// widget is what is in a widget's card: its head and its body, w × h cells;
// fit is how many cells of rowH its height holds.
func widget(p *nui.Page, kind nui.WidgetKind, w, h, fit int) {
	ws := ui.Untrack(p.Workspace)
	var count func() int
	if kind.Count != nil {
		count = nui.Pick(p, kind.Count).Get
	}
	var extra func()
	if kind.Extra != nil && !p.Phone {
		extra = func() { kind.Extra(p, ws, w, h) }
	}
	// Only the title row opens the widget's page (C11); a click anywhere
	// else in it stays on the Overview.
	open := func() { p.Go(kind.RouteOf(p.Workspace(), p.Phone)) }
	head := func() ui.Element { return kit.WidgetHead(kind.Icon, kind.Color, kind.Name(), count, w > 1, extra) }
	body := func() {
		ui.Column().Style(style.Gap(6), style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() { kind.Draw(p, ws, w, fit) })
	}
	if p.Phone && w == 1 && h == 1 {
		// A tile is one thing to tap: its title alone is no finger's target.
		ui.ButtonBase().Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Justify(style.Start), style.Gap(8), style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Label(kind.Name()).OnClick(open).Children(func() {
			head()
			body()
		})
		return
	}
	title := head().OnClick(open)
	if p.Phone {
		title.Style(style.Height(nui.PhoneTap), style.Margin(-11, 0))
	}
	body()
}

// card is one widget: its card at its cells, and in edit mode its jiggle,
// its − and its corner.
func (g *gridView) card(kind nui.WidgetKind, id string) {
	st := g.st
	var last grid.Placement
	place := func() grid.Placement {
		if pl, ok := find(g.shown.Get(), id); ok {
			last = pl
		}
		return last
	}
	mine := func() *dragState {
		if d := g.dragging(); d != nil && d.id == id {
			return d
		}
		return nil
	}
	// Where it goes: its cells, or after the pointer.
	type box struct {
		ui.Rect
		held bool
	}
	at := ui.NewMemo(func() box {
		c := g.size.Get()
		d := mine()
		if d == nil {
			return box{Rect: c.rect(place())}
		}
		r := c.rect(d.start)
		if d.resize {
			r.W, r.H = max(c.w*.7, r.W+d.dx), max(70, r.H+d.dy)
		} else {
			r.X, r.Y = r.X+d.dx, r.Y+d.dy
		}
		return box{r, true}
	})
	x, y, w, h := ui.NewAnimated(0, moveAnim), ui.NewAnimated(0, moveAnim), ui.NewAnimated(0, moveAnim), ui.NewAnimated(0, moveAnim)
	size := g.size.Peek()
	ui.Watch(at.Get, func(b, was box) {
		// It glides to its place, except at first, after the pointer, and
		// as the window changes size.
		now := g.size.Peek()
		still := b.held || was.W == 0 || now != size
		size = now
		for _, v := range []struct {
			a  *ui.Animated
			to float32
		}{{x, b.X}, {y, b.Y}, {w, b.W}, {h, b.H}} {
			if still {
				v.a.Jump(v.to)
			} else {
				v.a.Set(v.to)
			}
		}
	})
	turn := g.jiggle(len(id), func() bool { return mine() == nil })
	corner := ui.NewSignal(false) // the pointer is on the resize corner
	moved := func() bool { d := mine(); return d != nil && !d.resize }
	outer := ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(w.Get), style.Height(h.Get),
		ui.LivePose(ui.AnimatedPose{X: x, Y: y}), style.When(func() bool { return mine() != nil }, style.ZIndex(3)))
	outer.Children(func() {
		card := kit.WidgetCard().Label(kind.Name()).Style(style.Width(style.Fill), style.Height(style.Fill), ui.LivePose(ui.AnimatedPose{Rotate: turn}),
			style.When(moved, style.Opacity(.92), style.Shadow(style.BoxShadow{Y: 14, Blur: 36, Color: style.RGBA(30, 40, 80, .22)})),
			style.When(func() bool { return corner.Get() && st.editing.Get() }, style.Cursor(style.CursorResizeNWSE)))
		g.pick(card, id, corner)
		card.Children(func() {
			// Nothing in it takes a press while arranging: a press anywhere
			// on the card picks it up.
			ui.Column().Style(style.Gap(8), style.Grow(1), style.MinHeight(0), style.MinWidth(0)).IgnoreInput(st.editing).Children(func() {
				type cellsOf struct{ w, h, fit int }
				ui.DynamicOn(func() cellsOf {
					pl := place()
					// It lays out for as many cells of rowH as its height
					// holds, so rows stretched to the window show more of it
					// (0.0.23, E2).
					fit := pl.H
					if pl.H > 1 {
						fit = max(pl.H, int((g.size.Get().rect(pl).H+gap)/(rowH+gap)+.5))
					}
					return cellsOf{pl.W, pl.H, fit}
				}, func(c cellsOf) { widget(g.p, kind, c.w, c.h, c.fit) })
			})
			ui.Show(st.editing, func() { g.controls(id) })
		})
	})
}

// jiggle is a small turn back and forth while the grid is edited and on
// says so, each widget out of step (seed).
func (g *gridView) jiggle(seed int, on func() bool) *ui.Animated {
	const steps, period = 8, 280 * time.Millisecond
	turn := ui.NewAnimated(0, moveAnim)
	phase := float64(seed%5) * .7
	var frames []ui.Keyframe
	for i := range steps + 1 {
		t := float64(i) / steps
		frames = append(frames, ui.Keyframe{At: time.Duration(t * float64(period)), Value: float32(math.Sin(2*math.Pi*t+phase)) * .6, Ease: ui.Linear})
	}
	ui.Watch(func() bool { return g.st.editing.Get() && on() && !g.st.noJiggle }, func(on, _ bool) {
		if on {
			turn.Play(frames, ui.KeyframeOptions{Repeat: ui.RepeatForever})
		} else {
			turn.Jump(0)
		}
	})
	return turn
}

// controls are a widget's − (top left) and its resize corner.
func (g *gridView) controls(id string) {
	k := nui.Tok()
	remove := func() {
		save(g.p, grid.Compact(slices.DeleteFunc(slices.Clone(g.layout.Get()), func(o grid.Placement) bool { return o.ID == id })))
	}
	at := style.Of(style.Position(style.Absolute), style.Left(4), style.Top(4), style.ZIndex(2))
	if g.p.Phone { // a finger's target around it
		ui.ButtonBase().Style(at, style.Left(-6), style.Top(-6), style.Width(nui.PhoneTap), style.Height(nui.PhoneTap)).Label(nui.T("Remove")).OnClick(remove).Children(func() { kit.WidgetRemove().PassThrough(true) })
	} else {
		kit.WidgetRemove().Style(at).OnClick(remove)
	}
	// The corner only shows and names itself: the card takes the press
	// there (pick).
	ui.Box().Style(style.Position(style.Absolute), style.Right(0), style.Bottom(0), style.Width(cornerSize), style.Height(cornerSize), style.ZIndex(2)).
		PassThrough(true).Label(nui.T("Drag to resize")).Draw(func(pt *ui.Painter, r ui.Rect) {
		x1, y1 := r.X+r.W-6, r.Y+r.H-6
		stroke := func(d float32) {
			pt.StrokePath((&ui.Path{}).MoveTo(x1-d, y1).LineTo(x1, y1-d), 2, k.Text3)
		}
		stroke(10)
		stroke(5)
	})
}
