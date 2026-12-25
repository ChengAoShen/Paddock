//go:build !js

package pagetest

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// In a narrow window with the navigation open, a page head's title stays
// on one line: Subscriptions' figures beside it stood "订阅" up one
// character a line at 650 wide. (/quotas opens the same page scrolled to
// its subscriptions, its head out of view: /routing is measured.)
func TestNarrowHeadTitleOneLine(t *testing.T) {
	nui.SetLang("zh")
	client.SetLanguage("zh", true)
	defer nui.SetLang("en")
	for _, w := range []int{650, 800, 1100} {
		a, _ := newApp(t, "/routing")
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt := ui.NewTester(a.View, float32(w), 800)
		tt.Frame()
		if !tt.HasText(nui.T("Hide sidebar")) {
			a.ToggleNav()
		}
		for range 3 {
			tt.Frame()
		}
		var title ui.Rect
		for _, e := range tt.AccessAll() {
			if e.Name == "路由" && e.Role == ui.RoleText && e.Bounds.Y > nui.BarH && (title.H == 0 || e.Bounds.H > title.H) {
				title = e.Bounds
			}
		}
		if title.H == 0 {
			t.Fatalf("%d: no title", w)
		}
		if title.H > 40 || title.W < 40 {
			t.Errorf("%d wide: the title is %vx%v", w, title.W, title.H)
		}
	}
}
