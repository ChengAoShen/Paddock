package kit_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui/kit"
)

// popView is a column with a button at (x, y) opening a popover, and a
// line of text under the button.
func popView(open *bool, x, y float32, o kit.PopoverOpts) func(c *ui.Context) {
	return func(c *ui.Context) {
		ui.Column(c).FillWidth().FillHeight().Children(func() {
			ui.Box(c).Height(y)
			ui.Row(c).Children(func() {
				ui.Box(c).Width(x)
				b := ui.Button(c, "OPENER").Size(80, 28)
				if b.Clicked() {
					*open = !*open
				}
				kit.Popover(c, b, open, o, func() {
					ui.Text(c, "POPBODY")
					ui.Box(c).Height(120)
				})
			})
			ui.Text(c, "UNDER")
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
	open := false
	tt := ui.NewTester(popView(&open, 20, 40, kit.PopoverOpts{}), 600, 600)
	frames(tt)
	before, ok := tt.Find("UNDER")
	if !ok {
		t.Fatal("no UNDER")
	}
	if err := tt.Click("OPENER"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if !open || !tt.HasText("POPBODY") {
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
	open := false
	tt := ui.NewTester(popView(&open, 20, 540, kit.PopoverOpts{}), 600, 600)
	frames(tt)
	open = true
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
	open := false
	tt := ui.NewTester(popView(&open, 500, 40, kit.PopoverOpts{Width: 290}), 600, 600)
	frames(tt)
	open = true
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
	open := false
	tt := ui.NewTester(popView(&open, 300, 400, kit.PopoverOpts{Side: kit.Above, Align: kit.AlignEnd, Width: 200}), 600, 600)
	frames(tt)
	open = true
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
	open := false
	y := float32(40)
	view := func(c *ui.Context) { popView(&open, 20, y, kit.PopoverOpts{})(c) }
	tt := ui.NewTester(view, 600, 600)
	frames(tt)
	open = true
	frames(tt)
	if !tt.HasText("POPBODY") {
		t.Fatal("not open")
	}
	y = 2000
	frames(tt)
	if open {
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

// Left open and built again later (its page was left and opened again),
// a popover does not come back by itself.
func TestPopoverClosesWhenAnchorNew(t *testing.T) {
	open := true
	tt := ui.NewTester(popView(&open, 20, 40, kit.PopoverOpts{}), 600, 600)
	frames(tt)
	if open || tt.HasText("POPBODY") {
		t.Error("a popover open before its anchor was ever shown stayed open")
	}
}

// On a phone a popover is a sheet from the bottom (SPEC §9): its body
// sits in the window's lower part, across its width, not by the anchor.
func TestPopoverIsASheetOnAPhone(t *testing.T) {
	open := false
	tt := ui.NewTester(popView(&open, 20, 40, kit.PopoverOpts{}), 390, 844)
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
	open := true
	tt := ui.NewTester(func(c *ui.Context) {
		kit.Drawer(c, &open, "Drawer", func() { ui.Text(c, "inside") }, nil)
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
