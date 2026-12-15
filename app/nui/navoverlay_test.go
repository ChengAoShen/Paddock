package nui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The navigation expands the same way at every width: beside the page,
// which gives it the room. In a narrow window it was drawn over the page,
// whose title and controls showed through its glass.
// NAV_SHOTS=<dir> saves the pictures.
func TestNavExpandsBesideThePage(t *testing.T) {
	for _, width := range []int{1100, 800, 650} {
		b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: "/deliverables", Sync: true})
		tt := ui.NewTester(a.View, width, 800)
		tt.Frame()
		a.ToggleNav()
		tt.Frame()
		tt.Frame()
		var nav, page ui.Rect
		for _, e := range tt.AccessAll() {
			switch {
			case e.Name == "Main navigation":
				nav = e.Bounds
			case e.Name == "Deliverables" && e.Role == ui.RoleGroup && e.Bounds.Y >= nui.BarH && e.Bounds.H > 300:
				if page.W == 0 || e.Bounds.W > page.W {
					page = e.Bounds
				}
			}
		}
		if nav.W != nui.NavW {
			t.Errorf("%d wide: the navigation is %v wide, want %d", width, nav.W, nui.NavW)
		}
		if page.W == 0 || page.X < nav.X+nav.W {
			t.Errorf("%d wide: the page %v starts under the navigation %v", width, page, nav)
		}
		// It stays open after a page is chosen, like at any other width.
		a.Go("/plan")
		tt.Frame()
		tt.Frame()
		if !tt.HasText("Hide sidebar") {
			t.Errorf("%d wide: the navigation closed when a page was chosen", width)
		}
		if dir := os.Getenv("NAV_SHOTS"); dir != "" {
			a.Go("/deliverables")
			tt.Frame()
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, fmt.Sprintf("nav-expanded-%d.png", width)), tt.Image())
		}
		a.Close()
		b.Close()
	}
}
