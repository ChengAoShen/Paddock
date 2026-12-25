package nui_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/nui"
)

// A page with what scrolls sideways (a wide table and a code block in
// Markdown, a row of cards) and what scrolls down inside the page (a box
// of its own with code in it, a text area), in the window's scroll view.
var (
	axisMD    markdown.Options
	axisTable = "| " + strings.Join(cols("Head"), " | ") + " |\n|" + strings.Repeat("---|", 14) + "\n" +
		strings.Repeat("| "+strings.Join(cols("cell"), " | ")+" |\n", 4)
	axisCode  = "axisCode := " + strings.Repeat("wide ", 80) + "// end"
	axisInner = "innerCode := " + strings.Repeat("long ", 80)
	axisArea  string
	axisLines ui.Reader[ui.TextLines] // the text area's
)

func cols(word string) []string {
	var out []string
	for i := range 14 {
		out = append(out, fmt.Sprintf("%s %02d text", word, i+1))
	}
	return out
}

func init() {
	nui.SidewaysCode(&axisMD)
	var lines []string
	for i := range 40 {
		lines = append(lines, fmt.Sprintf("area line %02d", i))
	}
	axisArea = strings.Join(lines, "\n")
	var filler strings.Builder
	for i := range 30 {
		fmt.Fprintf(&filler, "Filler paragraph %02d, so that the page scrolls down.\n\n", i)
	}
	nui.Register(nui.PageDef{Head: "axis-test", Title: "Settings", View: func(p *nui.Page) {
		ui.Text("Plain text at the top")
		markdown.View("Some words.\n\n"+axisTable+"\nMore words.\n\n```go\n"+axisCode+"\n```\n", &axisMD)
		nui.ScrollX(nil).Style(style.Gap(12)).Children(func() {
			for i := range 8 {
				ui.Column().Style(style.Width(220), style.Height(80), style.NoShrink(true), style.Padding(8)).Children(func() { ui.Textf("Card %d", i+1) })
			}
		})
		nui.Scroll().Style(style.Height(160), style.NoShrink(true)).Children(func() {
			var inner strings.Builder
			for i := range 12 {
				fmt.Fprintf(&inner, "Inner line %02d.\n\n", i)
			}
			markdown.View("```\n"+axisInner+"\n```\n\n"+inner.String(), &axisMD)
		})
		ui.Text("Notes below")
		area := ui.TextArea(ui.NewSignal(axisArea)).Lines(4, 4)
		axisLines = area.TrackLines()
		area.Label("Notes")
		markdown.View(filler.String(), &axisMD)
	}})
}

// axisApp opens the page at 1000 × 900.
func axisApp(t *testing.T) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.ResetScrollAxisForTest()
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	a.Go("/axis-test")
	tt := tester(t, a.View, 1000, 900)
	for range 4 {
		tt.Frame()
	}
	return a, tt
}

func at(t *testing.T, tt *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q in %q", s, tt.Texts())
	}
	return r
}

// swipe sends a touchpad's gesture over s, n events of dx, dy 16 ms apart
// with a frame after each, and lets it end.
func swipe(t *testing.T, tt *ui.Tester, s string, dx, dy float32, n int) {
	t.Helper()
	r := at(t, tt, s)
	for _, e := range tt.AccessAll() {
		if strings.HasPrefix(e.Name, s) && e.Bounds.H > 0 {
			r = e.Bounds // what shows of it, in a box that scrolls
		}
	}
	x, y := r.X+min(30, r.W/2), r.Y+r.H/2
	for range n {
		tt.Advance(16 * time.Millisecond)
		tt.Scroll(ui.Point{X: x, Y: y}, dx, dy)
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
}

// A gesture down over a wide table, code or a row of cards, with the bit
// of sideways motion a touchpad's always has, scrolls the page and leaves
// them where they were; a sideways one moves them and not the page, and
// over plain text moves nothing (nor goes back).
func TestGestureKeepsItsAxis(t *testing.T) {
	a, tt := axisApp(t)
	// Text scrolled out of a container shows cut at its edge: a sideways
	// move shows on a probe further in (the code's line is one text).
	for _, c := range []struct{ target, probe string }{
		{"Head 01 text", "Head 06 text"}, {axisCode, axisCode}, {"Card 1", "Card 3"},
	} {
		target, probe := c.target, c.probe
		t.Run(target[:6], func(t *testing.T) {
			// The page starts at its top: scroll down a little first, so
			// that it can go back up.
			before := at(t, tt, target)
			swipe(t, tt, target, 3, 8, 6)
			after := at(t, tt, target)
			if after.X != before.X {
				t.Errorf("a gesture down moved it sideways: x %v, was %v", after.X, before.X)
			}
			if after.Y > before.Y-40 {
				t.Errorf("a gesture down left the page: y %v, was %v", after.Y, before.Y)
			}
			// Back up, the sideways part the other way.
			swipe(t, tt, target, -3, -8, 6)
			back := at(t, tt, target)
			if back.X != before.X || back.Y < after.Y+40 {
				t.Errorf("a gesture up: %v, was %v then %v", back, before, after)
			}
			// Sideways, with a bit of motion down.
			was := at(t, tt, probe)
			swipe(t, tt, target, 30, 3, 5)
			side := at(t, tt, probe)
			if side.X > was.X-5 || probe != axisCode && side.X > was.X-100 {
				t.Errorf("a sideways gesture did not move it: x %v, was %v", side.X, was.X)
			}
			if side.Y != was.Y {
				t.Errorf("a sideways gesture moved the page: y %v, was %v", side.Y, was.Y)
			}
			swipe(t, tt, target, -30, -3, 5)
			if got := a.Router.Path(); got != "/axis-test" {
				t.Fatalf("a sideways gesture went to %s", got)
			}
		})
	}
	// Over plain text a sideways gesture moves nothing.
	plain, table := at(t, tt, "Plain text at the top"), at(t, tt, "Head 01 text")
	swipe(t, tt, "Plain text at the top", -40, 2, 5)
	if got := at(t, tt, "Plain text at the top"); got != plain {
		t.Errorf("a sideways gesture over text moved the page: %v, was %v", got, plain)
	}
	if got := at(t, tt, "Head 01 text"); got != table {
		t.Errorf("a sideways gesture over text moved the table: %v, was %v", got, table)
	}
	if got := a.Router.Path(); got != "/axis-test" {
		t.Fatalf("a sideways gesture over text went to %s", got)
	}
}

// A gesture keeps its axis to its end: events of a gesture down that turn
// sideways for a moment (and of a sideways one that turn down) keep to it,
// until a pause ends it.
func TestGestureAxisLasts(t *testing.T) {
	_, tt := axisApp(t)
	before := at(t, tt, "Head 01 text")
	r := before
	x, y := r.X+30, r.Y+r.H/2
	send := func(dx, dy float32) {
		tt.Advance(16 * time.Millisecond)
		tt.Scroll(ui.Point{X: x, Y: y}, dx, dy)
		tt.Frame()
	}
	send(1, 6)
	send(1, 6)
	send(8, 2) // a wobble, more sideways than down
	send(8, 2)
	got := at(t, tt, "Head 01 text")
	if got.X != before.X {
		t.Fatalf("a wobble in a gesture down moved the table: x %v, was %v", got.X, before.X)
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	r = at(t, tt, "Head 01 text")
	probe := at(t, tt, "Head 06 text")
	x, y = r.X+30, r.Y+r.H/2
	send(10, 1)
	send(10, 1)
	send(1, 12) // a turn down in a sideways gesture
	send(1, 12)
	side := at(t, tt, "Head 06 text")
	if side.Y != probe.Y {
		t.Fatalf("a turn down in a sideways gesture moved the page: y %v, was %v", side.Y, probe.Y)
	}
	if side.X > probe.X-15 {
		t.Fatalf("the sideways gesture did not move the table: x %v, was %v", side.X, probe.X)
	}
}

// A mouse's wheel scrolls the page over a table, gliding; with Shift it
// scrolls the code sideways.
func TestWheelOverSideways(t *testing.T) {
	_, tt := axisApp(t)
	before := at(t, tt, "Head 01 text")
	tt.Wheel(ui.Point{X: before.X + 30, Y: before.Y + before.H/2}, 0, 40, false, 0)
	for range 20 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	after := at(t, tt, "Head 01 text")
	if after.X != before.X || after.Y > before.Y-30 {
		t.Fatalf("the wheel over a table: %v, was %v", after, before)
	}
	code := at(t, tt, axisCode)
	tt.Advance(time.Second)
	tt.Wheel(ui.Point{X: code.X + 30, Y: code.Y + code.H/2}, 0, 100, false, ui.Shift)
	for range 20 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	moved := at(t, tt, axisCode)
	if moved.Y != code.Y || moved.X > code.X-5 {
		t.Fatalf("Shift and the wheel over code: %v, was %v", moved, code)
	}
}

// What scrolls down inside the page still does, under a gesture down: a
// box of its own (also over the code in it), and a text area.
func TestNestedScrollsStillScroll(t *testing.T) {
	_, tt := axisApp(t)
	// Bring them into view.
	swipe(t, tt, "Plain text at the top", 0, 40, 6)
	for _, target := range []string{"Inner line 01.", axisInner} {
		inner := at(t, tt, "Inner line 04.")
		card := at(t, tt, "Card 1")
		swipe(t, tt, target, 2, 10, 4)
		if moved := at(t, tt, "Inner line 04."); moved.Y > inner.Y-30 {
			t.Errorf("%.12s: a gesture down left the box at %v (was %v)", target, moved.Y, inner.Y)
		}
		if got := at(t, tt, "Card 1"); got != card {
			t.Errorf("%.12s: a gesture down moved the page, not the box under the pointer: %v, was %v", target, got, card)
		}
	}
	// The text area shows its start: down, then.
	notes, card, was := at(t, tt, "Notes below"), at(t, tt, "Card 1"), axisLines.Peek().ScrollY
	tt.Advance(time.Second)
	for range 4 {
		tt.Advance(16 * time.Millisecond)
		tt.Scroll(ui.Point{X: notes.X + 30, Y: notes.Y + notes.H + 30}, 2, 10)
		tt.Frame()
	}
	if axisLines.Peek().ScrollY < was+30 {
		t.Errorf("a gesture down over the text area left it at %v (was %v)", axisLines.Peek().ScrollY, was)
	}
	if got := at(t, tt, "Card 1"); got != card {
		t.Errorf("a gesture down over the text area moved the page: %v, was %v", got, card)
	}
}

// A table in a list item is a table too (its lines indented); one in a
// block quote stays the toolkit's.
func TestTablesInLists(t *testing.T) {
	var o markdown.Options
	nui.SidewaysCode(&o)
	src := "1. First\n\n   | Name | Kind |\n   |---|---|\n   | alpha | one |\n\n> | Quoted | Head |\n> |---|---|\n> | beta | two |\n"
	tt := tester(t, func() { markdown.View(src, &o) }, 600, 400)
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"Name", "Kind", "alpha", "one", "Quoted", "beta", "two"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "|") {
			t.Errorf("a table shows as text: %q", s)
		}
	}
}
