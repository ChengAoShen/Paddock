package kit_test

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui/kit"
)

// popView is a column with a button at (x, y) opening a popover, and a
// line of text under the button.
func popView(open *ui.Signal[bool], x, y float32, o kit.PopoverOpts) func() {
	return popViewAt(open, x, func() float32 { return y }, o)
}

func popViewAt(open *ui.Signal[bool], x float32, y func() float32, o kit.PopoverOpts) func() {
	return func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Box().Style(s.Height(y), s.NoShrink(true))
			ui.Row().Children(func() {
				ui.Box().Style(s.Width(x))
				b := ui.Button("OPENER").Style(s.Width(80), s.Height(28))
				b.OnClick(func() {
					open.Set(!open.Peek())
				})
				kit.Popover(b, open, o, func(func()) {
					ui.Text("POPBODY")
					ui.Box().Style(s.Height(120))
				})
			})
			ui.Text("UNDER")
		})
	}
}

func frames(tt *ui.Tester) {
	for range 3 {
		tt.Frame()
	}
}

func inside(t *testing.T, r ui.Rect, w, h float32) {
	t.Helper()
	if r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h {
		t.Errorf("popover body %+v is outside the %vx%v window", r, w, h)
	}
}

// Opening takes no room: what is under the anchor stays put (SPEC §0.3).
func TestPopoverPushesNothingDown(t *testing.T) {
	open := ui.NewSignal(false)
	tt := ui.NewTester(popView(open, 20, 40, kit.PopoverOpts{}), 600, 600)
	frames(tt)
	before, ok := tt.Find("UNDER")
	if !ok {
		t.Fatal("no UNDER")
	}
	if err := tt.Click("OPENER"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if !open.Peek() || !tt.HasText("POPBODY") {
		t.Fatal("the popover did not open")
	}
	after, _ := tt.Find("UNDER")
	if after.Y != before.Y {
		t.Errorf("UNDER moved from y %v to %v as the popover opened", before.Y, after.Y)
	}
	anchor, _ := tt.Find("OPENER")
	body, _ := tt.Find("POPBODY")
	if body.Y < anchor.Y+anchor.H {
		t.Errorf("asked below, the popover (y %v) is not under its anchor (bottom %v)", body.Y, anchor.Y+anchor.H)
	}
}

// With no room below, it goes above the anchor.
func TestPopoverFlipsAbove(t *testing.T) {
	open := ui.NewSignal(false)
	tt := ui.NewTester(popView(open, 20, 540, kit.PopoverOpts{}), 600, 600)
	frames(tt)
	open.Set(true)
	frames(tt)
	anchor, _ := tt.Find("OPENER")
	body, ok := tt.Find("POPBODY")
	if !ok {
		t.Fatal("not open")
	}
	if body.Y > anchor.Y {
		t.Errorf("no room below, yet the popover (y %v) is not above its anchor (y %v)", body.Y, anchor.Y)
	}
	inside(t, body, 600, 600)
}

// At the window's right edge it moves left to stay inside.
func TestPopoverStaysInWindow(t *testing.T) {
	open := ui.NewSignal(false)
	tt := ui.NewTester(popView(open, 500, 40, kit.PopoverOpts{Width: 290}), 600, 600)
	frames(tt)
	open.Set(true)
	frames(tt)
	body, ok := tt.Find("POPBODY")
	if !ok {
		t.Fatal("not open")
	}
	inside(t, body, 600, 600)
	if body.X+290-14 > 600 { // the text starts inside the 14 padding
		t.Errorf("the popover at x %v runs past the window's right edge", body.X)
	}
}

// Above and end-aligned (the conversation's ⋯ menu): its right edge on
// the anchor's.
func TestPopoverAboveEnd(t *testing.T) {
	open := ui.NewSignal(false)
	tt := ui.NewTester(popView(open, 300, 400, kit.PopoverOpts{Side: ui.SideTop, Align: s.End, Width: 200}), 600, 600)
	frames(tt)
	open.Set(true)
	frames(tt)
	anchor, _ := tt.Find("OPENER")
	body, ok := tt.Find("POPBODY")
	if !ok {
		t.Fatal("not open")
	}
	if body.Y > anchor.Y {
		t.Errorf("asked above, the popover (y %v) is under its anchor (y %v)", body.Y, anchor.Y)
	}
	if body.X > anchor.X {
		t.Errorf("end-aligned 200 wide, the popover starts at %v, right of its 80-wide anchor at %v", body.X, anchor.X)
	}
}

// Scrolled out of the window, the anchor's popover closes.
func TestPopoverClosesWhenAnchorGone(t *testing.T) {
	open := ui.NewSignal(false)
	y := ui.NewSignal[float32](40)
	tt := ui.NewTester(popViewAt(open, 20, y.Get, kit.PopoverOpts{}), 600, 600)
	frames(tt)
	open.Set(true)
	frames(tt)
	if !tt.HasText("POPBODY") {
		t.Fatal("not open")
	}
	y.Set(2000)
	frames(tt)
	if open.Peek() {
		t.Error("the anchor left the window, the popover stayed open")
	}
}

func TestQuotaLevel(t *testing.T) {
	for _, c := range []struct {
		left int
		want string
	}{{100, "ok"}, {50, "ok"}, {49, "warn"}, {25, "warn"}, {24, "err"}, {0, "err"}} {
		got := map[bool]string{true: "ok"}[kit.QuotaLevel(c.left) == kit.Run.Tone()]
		if kit.QuotaLevel(c.left) == kit.Wait.Tone() {
			got = "warn"
		}
		if kit.QuotaLevel(c.left) == kit.Err.Tone() {
			got = "err"
		}
		if got != c.want {
			t.Errorf("QuotaLevel(%d) = %s, want %s", c.left, got, c.want)
		}
	}
}

// Left open as its page was left, a popover does not come back by itself:
// its anchor went, and it closed.
func TestPopoverClosesWithItsPage(t *testing.T) {
	open, page := ui.NewSignal(false), ui.NewSignal(true)
	tt := ui.NewTester(func() { ui.Show(page, popView(open, 20, 40, kit.PopoverOpts{})) }, 600, 600)
	open.Set(true)
	frames(tt)
	page.Set(false)
	frames(tt)
	page.Set(true)
	frames(tt)
	if open.Peek() || tt.HasText("POPBODY") {
		t.Errorf("open %v after its page was left and opened again", open.Peek())
	}
}

// On a phone a popover is a sheet from the bottom (SPEC §9): its body
// sits in the window's lower part, across its width, not by the anchor.
func TestPopoverIsASheetOnAPhone(t *testing.T) {
	open := ui.NewSignal(false)
	tt := ui.NewTester(popView(open, 20, 40, kit.PopoverOpts{}), 390, 844)
	frames(tt)
	if err := tt.Click("OPENER"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	r, ok := tt.Find("POPBODY")
	if !ok {
		t.Fatal("no popover body")
	}
	if r.Y < 844/2 {
		t.Errorf("the popover's body is at %v: by the anchor, not in a sheet at the bottom", r.Y)
	}
}

// A drawer stands at the window's right edge (SPEC §5, §7), not its left.
func TestDrawerAtRight(t *testing.T) {
	open := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		kit.Drawer(open, "Drawer", func(func()) { ui.Text("inside") }, nil)
	}, 1200, 800)
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find("inside")
	if !ok {
		t.Fatal("no drawer")
	}
	if r.X < 1200-kit.DrawerW {
		t.Fatalf("the drawer's body is at x %v, not at the right", r.X)
	}
}
