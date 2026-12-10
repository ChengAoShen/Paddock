package nui

import (
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"
)

// One axis per scroll gesture. A touchpad's swipe down always carries a
// little sideways motion, and the toolkit gives each scroll to the
// innermost container that moves (after the handlers), so a code block or
// a wide table under the pointer took that little and the page stood
// still. So a gesture has one axis, chosen as it starts and kept while it
// lasts (its momentum too; a pause of gestureGap ends it):
//
//   - a sideways gesture scrolls what scrolls sideways under the pointer
//     while it can move, and else nothing: the window takes the rest
//     (Leftover), so a swipe never goes back or forward and the page never
//     moves down;
//   - a gesture down scrolls what scrolls down, never what scrolls only
//     sideways: where what scrolls sideways under the pointer would take
//     the event's sideways part, the innermost scroll view around it
//     (Vertical) moves by the event's down part and takes it; where none
//     can, the window drops it.
//
// What scrolls sideways is of two kinds. A row (Sideways: cards, columns,
// strips) has a handler of its own. A code block or a table in Markdown
// (sidewaysBlock) has none, since an element with a handler keeps the text
// in it out of the selection around it ("a control owns its text"), and
// the text of a reply is selected across them: the scroll view it is in
// finds it under the pointer by where it was laid out.
//
// A mouse wheel turns down only (the toolkit glides its notches as it
// always did), and Shift turns it sideways: the toolkit does that too.

const (
	gestureGap = 150 * time.Millisecond // a pause this long ends a gesture
	gestureSet = 4                      // DIPs of travel that fix its axis
)

// gesture is the scroll gesture under way: the time of its last event,
// whether that was momentum, how far it went each way, and whether it is
// sideways. Every handler asks (sidewaysGesture) for the event it sees, the
// same event several times: that adds its travel again, both ways alike,
// so the axis is the same.
var gesture struct {
	at       time.Time
	momentum bool
	ax, ay   float32
	sideways bool
}

// sidewaysGesture reports whether ev belongs to a sideways gesture,
// following the gesture with it: one starts after a pause, and where the
// fingers touch again after a fling's momentum. Its axis is the way its
// first gestureSet DIPs went, more sideways than down; until then, the
// way it went so far.
func sidewaysGesture(ev ui.InputEvent) bool {
	g := &gesture
	if ev.Time.Sub(g.at) > gestureGap || ev.Time.Before(g.at) || g.momentum && !ev.Momentum {
		g.ax, g.ay = 0, 0
	}
	g.at, g.momentum = ev.Time, ev.Momentum
	if g.ax+g.ay < gestureSet {
		dx, dy := absf(ev.DX), absf(ev.DY)
		if shiftedWheel(ev) {
			dx, dy = dy, 0
		}
		g.ax, g.ay = g.ax+dx, g.ay+dy
		g.sideways = g.ax > g.ay
	}
	return g.sideways
}

// shiftedWheel tells a scroll with Shift that goes only down, which the
// toolkit turns sideways for the scroll containers (a mouse's wheel with
// Shift): handlers leave it to them, so that its notches glide.
func shiftedWheel(ev ui.InputEvent) bool { return ev.Mods&ui.Shift != 0 && ev.DX == 0 }

// touchOS: a finger's pan already keeps to the axis it started on (the
// toolkit locks it), with its rubber band; a gesture down is left to it.
var touchOS = runtime.GOOS == "ios" || runtime.GOOS == "android"

// down is what the handlers found for the event of a gesture down that
// they leave, from the innermost out: one that something sideways under
// the pointer would take (marked) goes to a scroll view around it
// (Vertical), else the window drops it (Leftover); one a scroll view
// inside a row will move (claimed) is left to the toolkit, which moves
// that view rather than the row. It holds the event's deltas, and is good
// for that event only: handlers see it within a moment.
var down struct {
	dx, dy  float32
	at      time.Time
	claimed bool
}

func noteDown(ev ui.InputEvent, claimed bool) {
	down.dx, down.dy, down.at, down.claimed = ev.DX, ev.DY, time.Now(), claimed
}

// downNote reports what the handlers found for ev: whether they marked or
// claimed it.
func downNote(ev ui.InputEvent) (marked, claimed bool) {
	if down.at.IsZero() || down.dx != ev.DX || down.dy != ev.DY || time.Since(down.at) > 50*time.Millisecond {
		return false, false
	}
	return !down.claimed, down.claimed
}

func clearDown() { down.at = time.Time{} }

// blocks are the code blocks and tables of Markdown that scroll sideways
// (sidewaysBlock), where the frame built at that time laid them out.
var blocks struct {
	at   time.Time
	list []block
}

type block struct {
	s *ui.ScrollState
	r ui.Rect
}

// sidewaysBlock has sc, a code block's or a table's container that scrolls
// sideways, keep its place in a ScrollState of its own, which the scroll
// view around it (Vertical) moves; it has no handler (see above).
func sidewaysBlock(c *ui.Context, sc ui.Element) ui.Element {
	s := ui.Local(sc, "nui.block", func() ui.ScrollState { return ui.ScrollState{} })
	sc.TrackScroll(s)
	if now := c.Now(); !now.Equal(blocks.at) {
		blocks.at, blocks.list = now, blocks.list[:0]
	}
	blocks.list = append(blocks.list, block{s, sc.LayoutBounds()})
	return sc
}

// blockAt is the block at (x, y) in the window, nil where there is none.
func blockAt(x, y float32) *ui.ScrollState {
	for i := len(blocks.list) - 1; i >= 0; i-- {
		b := blocks.list[i]
		if x >= b.r.X && x < b.r.X+b.r.W && y >= b.r.Y && y < b.r.Y+b.r.H {
			return b.s
		}
	}
	return nil
}

// Vertical has sc, a scroll view (ui.Scroll, a ui.List, a text area),
// keep its place in s (in a place of its own when s is nil) and route the
// scrolls over it by their gesture's axis: a sideways gesture moves the
// block under the pointer (sidewaysBlock); a gesture down's event that
// something sideways under the pointer would take moves the view, while
// it can. Every other scroll goes on as without it.
func Vertical(sc ui.Element, s *ui.ScrollState) ui.Element {
	if s == nil {
		s = ui.Local(sc, "nui.vertical", func() ui.ScrollState { return ui.ScrollState{} })
	}
	sc.TrackScroll(s)
	at := sc.LayoutBounds()
	sc.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || shiftedWheel(ev) {
			return false
		}
		b := blockAt(at.X+ev.X, at.Y+ev.Y)
		if sidewaysGesture(ev) {
			return b != nil && moveBy(&b.X, b.MaxX, ev.DX)
		}
		if ev.DX == 0 || touchOS {
			return false // the toolkit moves it down, or a finger's pan
		}
		if marked, _ := downNote(ev); !marked && (b == nil || !canMove(b.X, b.MaxX, ev.DX)) {
			if canMove(s.Y, s.MaxY, ev.DY) {
				noteDown(ev, true) // the toolkit moves this view, or one in it
			}
			return false
		}
		if moveBy(&s.Y, s.MaxY, ev.DY) {
			clearDown()
			return true
		}
		noteDown(ev, false) // for a view around this one
		return false
	})
	return sc
}

// Leftover is the window's handler of the scrolls nothing inside took: it
// takes those of a sideways gesture (a swipe went back or forward in the
// history, as a browser's does, and left a page by accident; the mouse's
// side buttons, the toolbar's arrows and ⌘[ ⌘] still go), any more
// sideways than down that no scroll view claimed, and a gesture down's
// event that only something sideways would have taken.
func Leftover(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputScroll || shiftedWheel(ev) {
		return false
	}
	marked, claimed := downNote(ev)
	clearDown()
	switch {
	case marked:
		return true
	case sidewaysGesture(ev):
		return true
	case claimed:
		return false
	}
	return absf(ev.DX) > absf(ev.DY)
}

// moveBy moves *v by d within 0 and end, and reports whether it moved.
func moveBy(v *float32, end, d float32) bool {
	n := min(max(*v+d, 0), end)
	if n == *v {
		return false
	}
	*v = n
	return true
}

// canMove reports whether v would move by d within 0 and end.
func canMove(v, end, d float32) bool { return moveBy(&v, end, d) }
