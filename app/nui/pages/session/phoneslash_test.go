package session

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The slash and mention menus float over the conversation on the
// composer's top edge: the composer keeps its place and height while they
// show, they end above it and stay inside the window; Escape and a press
// outside close them. On a phone (390 and 320 wide, an inset at the
// bottom) and on the desktop.
func TestComposerMenusFloatAbove(t *testing.T) {
	type size struct {
		w, h  int
		phone bool
	}
	for _, sz := range []size{{390, 844, true}, {320, 568, true}, {1440, 900, false}} {
		for _, typed := range []string{"/", "@"} {
			a, _ := newApp(t, "/session/a-lead", sz.phone)
			view := a.View
			if sz.phone {
				view = a.PhoneView("/session/a-lead")
			}
			tt := window(t, view, float32(sz.w), float32(sz.h))
			if sz.phone {
				tt.SetInsets(47, 0, 34, 0)
			}
			frames(tt, 3)
			field := func() ui.Rect {
				n, ok := tt.AccessByRole(ui.RoleTextField, "Send a message")
				if !ok {
					t.Fatalf("no composer in %q", tt.Texts())
				}
				return n.Bounds
			}
			if err := tt.Click("Send a message"); err != nil {
				t.Fatal(err)
			}
			frames(tt, 2)
			tt.Type(typed)
			frames(tt, 3)
			row := "/btw"
			if typed == "@" {
				row = "@Backend"
			}
			r, ok := tt.Find(row)
			if !ok {
				t.Fatalf("%v %q: no menu in %q", sz, typed, tt.Texts())
			}
			open := field()
			if r.Y+r.H > open.Y-12-6 { // the box's padding, a gap
				t.Errorf("%v %q: the menu's row %v is not above the composer (%v)", sz, typed, r, open)
			}
			if r.Y < 0 || r.X < 0 || r.X+r.W > float32(sz.w) {
				t.Errorf("%v %q: the menu's row %v is out of the window", sz, typed, r)
			}
			tt.Key(0, ui.KeyEscape)
			frames(tt, 2)
			if tt.HasText(row) {
				t.Errorf("%v %q: Escape left the menu open", sz, typed)
			}
			// The same draft without the menu: the composer is where it was.
			if closed := field(); open.H != closed.H || open.Y != closed.Y {
				t.Errorf("%v %q: the composer moved or grew with the menu: %v, closed %v", sz, typed, open, closed)
			}
			tt.Type("b")
			frames(tt, 2)
			if typed == "/" && !tt.HasText("/btw") {
				t.Fatalf("%v: typing did not show the menu again: %q", sz, tt.Texts())
			}
			if typed == "/" {
				tt.ClickAt(ui.Point{X: float32(sz.w) / 2, Y: 140}) // the conversation, above the menu
				frames(tt, 2)
				if tt.HasText("/btw") {
					t.Errorf("%v: a press outside left the menu open", sz)
				}
			}
		}
	}
}
