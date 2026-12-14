package nui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// menuWindow is a window with a ⋯ near its top and a row under it with a
// right-click menu, both drawn with the shared looks.
func menuWindow(w, h int) *ui.Tester {
	items := func(m *ui.Menu) {
		MenuGroup(m, "a", "Open", true)
		m.Item("Rename…")
		MenuGroup(m, "b", "Danger", false)
		m.Item("Delete…").Danger()
	}
	return ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(20).Gap(10).Children(func() {
			IconBtn(c, "more", "More", 14).PopoverMenuButton(items, MenuLook(c))
			ui.Text(c, "A row").PopoverMenu(items, ContextLook(c))
			ui.Button(c, "Plain").PopoverMenuButton(items, PlainLook(c))
		})
	}, w, h)
}

// On a phone every ⋯ and right-click menu is a sheet from the bottom of
// the window (SPEC §9), keeping its items and groups; on a computer it
// stays by its button.
func TestMenusAreSheetsOnPhone(t *testing.T) {
	for _, open := range []func(tt *ui.Tester) error{
		func(tt *ui.Tester) error { return tt.Click("More") },
		func(tt *ui.Tester) error { return tt.RightClick("A row") },
		func(tt *ui.Tester) error { return tt.Click("Plain") },
	} {
		tt := menuWindow(390, 844)
		tt.Frame()
		if err := open(tt); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			tt.Frame()
		}
		del, ok := tt.Find("Delete…")
		if !ok {
			t.Fatalf("no menu: %q", tt.Texts())
		}
		if !tt.HasText("Open") || !tt.HasText("Rename…") {
			t.Errorf("the sheet lost its groups or items: %q", tt.Texts())
		}
		if del.Y < 844-160 {
			t.Errorf("the phone's menu is at y=%v, not a sheet at the bottom of 844", del.Y)
		}
		if del.X > 40 {
			t.Errorf("the phone's menu starts at x=%v: not the window's width", del.X)
		}
	}

	tt := menuWindow(1200, 800)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	del, ok := tt.Find("Delete…")
	if !ok {
		t.Fatalf("no menu: %q", tt.Texts())
	}
	if del.Y > 300 {
		t.Errorf("the computer's menu is at y=%v, not by its ⋯", del.Y)
	}
}
