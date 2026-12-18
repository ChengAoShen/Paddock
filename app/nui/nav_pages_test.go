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

// Every entry shows in two groups under their labels, More is gone,
// Quotas is one entry (Routing is one of its sections since 0.0.22),
// Devices has a row of its own above Settings at the bottom.
func TestSidebarPagesGroups(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	var ys []float32
	for _, s := range []string{"Work", "Overview", "Team board", "Conversations", "Plan", "Deliverables",
		"Resources", "Quotas", "Agent programs", "Extensions", "Devices", "Settings"} {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q in the sidebar: %q", s, tt.Texts())
		}
		if r.X > nui.NavW+nui.InsetPx {
			continue // a page's own text
		}
		ys = append(ys, r.Y)
	}
	for i := 1; i < len(ys); i++ {
		if ys[i] <= ys[i-1] {
			t.Fatalf("sidebar out of order: %v", ys)
		}
	}
	if _, ok := tt.Access("More"); ok {
		t.Fatal("More is still in the sidebar")
	}
	if _, ok := tt.Access("Quotas & Routing"); ok {
		t.Fatal("the old combined entry still shows")
	}
	if err := tt.Click("Quotas"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Router.Path() != "/quotas" {
		t.Fatalf("Quotas went to %q", a.Router.Path())
	}
	if err := tt.Click("Routing"); err != nil { // its own entry again (0.0.23)
		t.Fatal(err)
	}
	tt.Frame()
	if a.Router.Path() != "/routing" {
		t.Fatalf("Routing went to %q", a.Router.Path())
	}
}

// The right-click menu hides an entry, brings it back from "Show hidden",
// and restores the default; Devices has no Hide; a plain click on a
// draggable entry still goes to its page.
func TestSidebarPagesMenu(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Agent programs"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Router.Path() != "/agents" {
		t.Fatalf("click went to %q", a.Router.Path())
	}
	if err := tt.RightClick("Plan"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Hide from sidebar"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if s := navLayout(a); !s.IsHidden("schedule") {
		t.Fatalf("not hidden: %+v", s)
	}
	if _, ok := tt.Find("Plan"); ok {
		t.Fatal("a hidden entry still shows")
	}
	if l := nui.ParseNavLayout(a.Settings().NavLayout); l.Phone != nil {
		t.Fatal("arranging the computer's sidebar stored the phone's")
	}
	if err := tt.RightClick("Devices"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, m := range tt.Menu() {
		if m == "Hide from sidebar" {
			t.Fatalf("Devices can be hidden: %q", tt.Menu())
		}
	}
	if err := tt.ChooseMenuItem("Show hidden (1)", "Plan"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if navLayout(a).IsHidden("schedule") || !tt.HasText("Plan") {
		t.Fatal("not shown again")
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

// Dragging an entry onto another of its group puts it before that one;
// onto an entry of the other group it does not move.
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
	drag("Deliverables", "Team board")
	s := navLayout(a)
	if s.Work[2] != "deliverables" {
		t.Fatalf("drop on Team board = %+v", s)
	}
	drag("Extensions", "Quotas")
	s = navLayout(a)
	if s.Res[0] != "library" {
		t.Fatalf("drop on Quotas = %+v", s)
	}
	before := a.Settings().NavLayout
	drag("Overview", "Devices")
	if a.Settings().NavLayout != before {
		t.Fatalf("a drop on the other group moved it: %+v", navLayout(a))
	}
	if a.Router.Path() != "/settings" {
		t.Fatalf("a drag navigated to %q", a.Router.Path())
	}
}

// On the rail every entry is an icon; Devices goes to its page, and there
// is no More menu.
func TestSidebarRail(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	a.ToggleNav()
	tt.Frame()
	if _, ok := tt.Access("More"); ok {
		t.Fatal("More on the rail")
	}
	if err := tt.Click("Devices"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Router.Path() != "/devices" {
		t.Fatalf("went to %q", a.Router.Path())
	}
}

// The Hub's state is no row of its own: while it answers nothing says so
// in the sidebar; when it stops, Devices carries a red dot, on the rail
// too.
func TestSidebarHubOfflineDot(t *testing.T) {
	src := newAwayHub()
	a := awayApp(t, src, "/settings", "en")
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	for _, s := range []string{"Hub offline", "Hub running", "Hub online, pool not answering"} {
		if tt.HasText(s) {
			t.Fatalf("%q while the Hub answers", s)
		}
	}
	src.goDown(a)
	frames(tt, 3)
	dot, ok := tt.Find("Hub offline")
	dev, ok2 := tt.Find("Devices")
	if !ok || !ok2 {
		t.Fatalf("no red dot on Devices while the Hub is offline: %q", tt.Texts())
	}
	if mid := dot.Y + dot.H/2; mid < dev.Y || mid > dev.Y+dev.H || dot.X < dev.X {
		t.Fatalf("the dot %v is not on Devices %v", dot, dev)
	}
	a.ToggleNav()
	frames(tt, 2)
	if !tt.HasText("Hub offline") {
		t.Fatal("no red dot on the rail's Devices")
	}
}

// The Hub answers but its pool does not (every request fails): Devices
// carries an orange dot, on the rail too.
func TestSidebarPoolDownDot(t *testing.T) {
	src := newAwayHub()
	a := awayApp(t, src, "/settings", "en")
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	if tt.HasText("Hub online, pool not answering") {
		t.Fatal("orange dot while the pool answers")
	}
	src.poolDown.Store(true)
	a.Refresh()
	frames(tt, 3)
	dot, ok := tt.Find("Hub online, pool not answering")
	dev, ok2 := tt.Find("Devices")
	if !ok || !ok2 {
		t.Fatalf("no orange dot on Devices while the pool is down: %q", tt.Texts())
	}
	if mid := dot.Y + dot.H/2; mid < dev.Y || mid > dev.Y+dev.H || dot.X < dev.X {
		t.Fatalf("the dot %v is not on Devices %v", dot, dev)
	}
	if tt.HasText("Hub offline") {
		t.Fatal("the red dot while the Hub answers")
	}
	a.ToggleNav()
	frames(tt, 2)
	if !tt.HasText("Hub online, pool not answering") {
		t.Fatal("no orange dot on the rail's Devices")
	}
}
