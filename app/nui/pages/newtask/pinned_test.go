package newtask_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// With a team of several agents, Start can always be reached: held beside
// the steps in two columns however far the page scrolls; in one column it
// follows the steps (pinned over them it hid their last rows), so it is
// below the fold at the top and in view at the end.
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
		inView := func() bool {
			b, ok := tt.AccessByRole(ui.RoleButton, "Start")
			return ok && b.Bounds.W > 0 && b.Bounds.H > 0 && b.Bounds.Y >= 0 && b.Bounds.Y+b.Bounds.H <= size[1]
		}
		oneColumn := size[0] < 1100
		if inView() == oneColumn {
			t.Errorf("%vx%v at the top: Start in view %v", size[0], size[1], !oneColumn)
		}
		for range 10 {
			tt.Scroll(size[0]/3, size[1]/2, 0, 300)
			frames(tt, 1)
		}
		if !inView() {
			t.Errorf("%vx%v scrolled to the end: Start not in view", size[0], size[1])
		}
	}
}
