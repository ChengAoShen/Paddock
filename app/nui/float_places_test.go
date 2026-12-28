package nui_test

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// newMenuAsks has the "＋ New" menu note what it was asked for.
func newMenuAsks(t *testing.T) func() *nui.NewAt {
	was := nui.NewMenuLayer
	t.Cleanup(func() { nui.NewMenuLayer = was })
	var got *nui.NewAt
	nui.NewMenuLayer = func(_ *nui.Page, at nui.NewAt, _ func()) { got = &at }
	return func() *nui.NewAt { at := got; got = nil; return at }
}

// near: the same place, but for how a float is rounded.
func near(a, b ui.Rect) bool {
	d := func(x, y float32) bool { return x-y < .01 && y-x < .01 }
	return d(a.X, b.X) && d(a.Y, b.Y) && d(a.W, b.W) && d(a.H, b.H)
}

func center(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }

// "Add an agent" gives the menu the place of the button pressed: a row's
// ＋, or the row's "…" its menu was opened by. ⌘N gives none.
func TestAddAgentOpensAtItsButton(t *testing.T) {
	asked := newMenuAsks(t)
	a, _ := newApp(t, "/settings")
	tt := window(t, a, 1440, 900)
	settle(tt)
	row, ok := tt.Find("Coordinator")
	if !ok {
		t.Fatal("no row")
	}
	tt.MoveTo(center(row))
	tt.Frame()
	onRow := func(r ui.Rect) bool { y := center(r).Y; return r.W > 0 && y > row.Y && y < row.Y+row.H }
	plus, ok := tt.Find("Add an agent under it…")
	if !ok || !onRow(plus) {
		t.Fatalf("the first ＋ is at %v, the row at %v", plus, row)
	}
	tt.ClickAt(center(plus))
	tt.Frame()
	at := asked()
	if at == nil || at.Parent == "" || at.Anchor != plus {
		t.Fatalf("the ＋ at %v asked for %+v", plus, at)
	}
	id := at.Parent

	// The "…" is right of the ＋.
	press := ui.Point{X: plus.X + plus.W + 14, Y: center(plus).Y}
	tt.ClickAt(press)
	settle(tt)
	var item ui.Rect
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleMenuItem && strings.HasPrefix(x.Name, "Add an agent under it…") {
			item = x.Bounds
		}
	}
	if item.W == 0 {
		t.Fatal("no menu under the row's …")
	}
	tt.ClickAt(center(item))
	settle(tt)
	if at = asked(); at == nil || at.Parent != id || !onRow(at.Anchor) || !at.Anchor.Contains(press) || at.Anchor.W != 18 {
		t.Fatalf("the menu of the button at %v asked for %+v", press, at)
	}

	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	if at = asked(); at == nil || at.Anchor != (ui.Rect{}) {
		t.Fatalf("⌘N asked for %+v", at)
	}
}

// So does the list of a conversation's path: its item gives the place of the
// part of the path that opened it.
func TestCrumbAddAgentOpensAtTheCrumb(t *testing.T) {
	asked := newMenuAsks(t)
	a, _ := newApp(t, "/session/a-backend")
	tt := window(t, a, 1440, 900)
	settle(tt)
	var crumb ui.Rect
	for _, x := range tt.AccessAll() {
		if strings.HasPrefix(x.Name, "Show who is around ") {
			crumb = x.Bounds // the last: the agent
		}
	}
	tt.ClickAt(center(crumb))
	settle(tt)
	var item ui.Rect
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleButton && x.Name == "Add an agent under it…" {
			item = x.Bounds
		}
	}
	if crumb.W == 0 || item.W == 0 {
		t.Fatalf("crumb %v, item %v", crumb, item)
	}
	tt.ClickAt(center(item))
	settle(tt)
	if at := asked(); at == nil || at.Parent != "a-backend" || !near(at.Anchor, crumb) {
		t.Fatalf("the path's part at %v asked for %+v", crumb, at)
	}
}

// A sidebar row's card is beside the sidebar, its top on the row's, and
// the pointer goes on to another row, whose card it is then.
func TestHoverCardBesideTheSidebar(t *testing.T) {
	a, _ := newApp(t, "/settings")
	tt := window(t, a, 1440, 900)
	settle(tt)
	nav, ok := tt.Find("Main navigation")
	if !ok {
		t.Fatal("no sidebar")
	}
	card := func(name string) ui.Rect {
		t.Helper()
		row, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no row %q", name)
		}
		tt.MoveTo(center(row))
		tt.Advance(2 * time.Second)
		for _, x := range tt.AccessAll() {
			if x.Role != ui.RoleTooltip {
				continue
			}
			r := x.Bounds
			if r.W != 280 || r.X < nav.X+nav.W || r.Y < row.Y-10 || r.Y > row.Y {
				t.Errorf("%q: the card is at %v, its row %v, the sidebar %v", name, r, row, nav)
			}
			return r
		}
		t.Fatalf("%q: no card", name)
		return ui.Rect{}
	}
	first := card("Explore")
	second := card("Backend")
	if first == second {
		t.Error("the card did not go on to the other row")
	}
}

// A dropdown by the window's bottom edge opens above its button, inside the
// window; Escape and a press outside close it, and it follows its button as
// the window is resized.
func TestDropdownNearTheBottom(t *testing.T) {
	nui.SetLang("en")
	open := ui.NewSignal(false)
	tt := tester(t, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Spacer()
			b := nui.Btn("Open it", "", nui.BtnDefault, nui.BtnMd).Style(s.Width(100), s.Margin(0, 0, 12, 40)).OnClick(func() { open.Set(!open.Peek()) })
			nui.Popover(b, open, nui.PopoverOpts{Title: "Panel"}, func(func()) {
				ui.Box().Style(s.Height(160), s.NoShrink(true))
			})
		})
	}, 900, 600)
	place := func(when string, h float32) {
		t.Helper()
		b, _ := tt.Find("Open it")
		p, ok := tt.Find("Panel")
		if !ok || p.Y < 0 || p.Y+p.H > b.Y || b.Y-p.Y-p.H > 10 || b.Y+b.H > h {
			t.Errorf("%s: panel %v (%v), button %v", when, p, ok, b)
		}
	}
	click(t, tt, "Open it")
	place("opened", 600)
	tt.Resize(900, 480)
	settle(tt)
	place("window made smaller", 480)
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if open.Peek() {
		t.Error("Escape left it open")
	}
	click(t, tt, "Open it")
	tt.ClickAt(ui.Point{X: 800, Y: 40})
	settle(tt)
	if open.Peek() {
		t.Error("a press outside left it open")
	}
}
