package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

func navLayout(a *nui.App) nui.NavSet {
	l := nui.ParseNavLayout(a.Settings().NavLayout)
	return l.Desktop.Effective()
}

// More starts closed, its pages hidden; it opens in place and remembers
// it. The right-click menu tucks a page away, pins it back and restores
// the default; a plain click on a draggable entry still goes to its page.
func TestSidebarPagesMenu(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if tt.HasText("Agent programs") {
		// Settings no longer links them either.
		t.Fatalf("More's pages show while it is closed: %q", tt.Texts())
	}
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Agent programs") || !navLayout(a).MoreOpen {
		t.Fatal("More did not open in place, or did not remember it")
	}
	if err := tt.Click("Agent programs"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Router.Path() != "/agents" {
		t.Fatalf("click went to %q", a.Router.Path())
	}
	if err := tt.RightClick("Schedule"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Tuck into More"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if s := navLayout(a); !s.InMore("schedule") {
		t.Fatalf("not tucked away: %+v", s)
	}
	if l := nui.ParseNavLayout(a.Settings().NavLayout); l.Phone != nil {
		t.Fatal("arranging the computer's sidebar stored the phone's")
	}
	if err := tt.RightClick("Schedule"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Pin to sidebar"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if navLayout(a).InMore("schedule") {
		t.Fatal("not pinned back")
	}
	if err := tt.RightClick("Overview"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Restore default"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Settings().NavLayout != "" {
		t.Fatalf("restore left %q", a.Settings().NavLayout)
	}
}

// Dragging an entry onto More tucks it away; dragging it onto a pinned
// entry puts it back before that one.
func TestSidebarPagesDrag(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	drag := func(from, to string) {
		t.Helper()
		f, ok := tt.Find(from)
		g, ok2 := tt.Find(to)
		if !ok || !ok2 {
			t.Fatalf("no %q or %q", from, to)
		}
		x, y := f.X+f.W/2, f.Y+f.H/2
		tx, ty := g.X+g.W/2, g.Y+g.H/2
		tt.Press(x, y)
		tt.Frame()
		for i := 1; i <= 8; i++ {
			tt.Move(x+(tx-x)*float32(i)/8, y+(ty-y)*float32(i)/8)
			tt.Frame()
		}
		tt.Release(tx, ty)
		tt.Frame()
		tt.Frame()
	}
	drag("Deliverables", "More")
	if s := navLayout(a); !s.InMore("deliverables") {
		t.Fatalf("drop on More did not tuck it away: %+v", s)
	}
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	drag("Deliverables", "Team board")
	s := navLayout(a)
	if s.InMore("deliverables") || s.Pinned[1] != "deliverables" {
		t.Fatalf("drop on Team board = %+v", s)
	}
	if a.Router.Path() != "/settings" {
		t.Fatalf("a drag navigated to %q", a.Router.Path())
	}
}

// On the rail More is a menu of its pages.
func TestSidebarMoreRail(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	a.ToggleNav()
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Devices"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if a.Router.Path() != "/devices" {
		t.Fatalf("went to %q", a.Router.Path())
	}
}
