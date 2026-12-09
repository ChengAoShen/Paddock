package newtask_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// The pinned start card is the sheet's surface: what scrolls behind it
// does not show through (its frost let the steps' words through in a
// narrow window). Its padding above "Permissions" is one colour however
// far the page scrolls.
func TestPinnedStartOpaque(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/new")
	tt := ui.NewTester(a.View, 900, 700)
	frames(tt, 3)
	if err := tt.Click("Lead + workers"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	for i := range 12 {
		r, ok := tt.Find("Permissions")
		if !ok {
			t.Fatalf("no Permissions: %q", tt.Texts())
		}
		img := tt.Image()
		sx := float32(img.Bounds().Dx()) / 900
		y := int((r.Y - 7) * sx)
		first := img.At(int(r.X*sx), y)
		for x := int(r.X * sx); x < int((r.X+300)*sx); x++ {
			if img.At(x, y) != first {
				t.Fatalf("scroll %d: the pinned card shows what is behind it at x=%d (%v, %v)", i, x, img.At(x, y), first)
			}
		}
		tt.Scroll(300, 300, 0, 60)
		frames(tt, 1)
	}
	if os.Getenv("NUI_SHOTS") != "" {
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		for _, w := range []int{1000, 1440} {
			zt := ui.NewTester(a.View, w, 700)
			frames(zt, 3)
			for range 4 {
				zt.Scroll(300, 300, 0, 60)
				frames(zt, 1)
			}
			shot(t, zt, "new-pinned-zh-"+itoa(w))
		}
	}
}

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
