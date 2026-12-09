package newtask_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// With a team of several agents, Start stays in view: pinned to the
// bottom in one column, held beside the steps in two, however far the
// page scrolls.
func TestStartStaysInView(t *testing.T) {
	nui.SetLang("en")
	for _, size := range [][2]float32{{900, 700}, {1440, 700}} {
		a, _ := newApp(t, "/new")
		tt := ui.NewTester(a.View, int(size[0]), int(size[1]))
		frames(tt, 3)
		if err := tt.Click("Lead + workers"); err != nil {
			t.Fatal(err)
		}
		frames(tt, 2)
		visible := func(when string) {
			t.Helper()
			b, ok := tt.AccessByRole(ui.RoleButton, "Start")
			if !ok || b.Bounds.W == 0 || b.Bounds.H == 0 || b.Bounds.Y < 0 || b.Bounds.Y+b.Bounds.H > size[1] {
				t.Errorf("%vx%v %s: Start at %+v (found %v)", size[0], size[1], when, b.Bounds, ok)
			}
		}
		visible("at the top")
		for range 10 {
			tt.Scroll(size[0]/3, size[1]/2, 0, 300)
			frames(tt, 1)
		}
		visible("scrolled down")
	}
}
