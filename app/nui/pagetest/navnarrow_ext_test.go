//go:build !js

package pagetest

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

// Extensions in a narrow window with the sidebar open: the featured card
// has a row to itself and the first compact card under it is whole, its
// Install button in sight (beside the featured card the compact cards
// were cut off). NAV_SHOTS=<dir> saves the pictures.
func TestExtensionsNarrow(t *testing.T) {
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	for _, width := range []int{650, 800} {
		b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: "/library?tab=skill", Sync: true})
		tt := ui.NewTester(a.View, float32(width), 900)
		tt.Frame()
		a.ToggleNav()
		for i := 0; i < 4; i++ {
			tt.Frame()
		}
		installs := 0
		for _, e := range tt.AccessAll() {
			if e.Name == "Install" && e.Role == ui.RoleButton && e.Bounds.W > 0 && e.Bounds.X+e.Bounds.W <= float32(width)-nui.InsetPx && e.Bounds.Y < 900 {
				installs++
			}
		}
		if installs < 2 {
			t.Errorf("%d wide: %d Install buttons whole in sight, want the featured card's and a compact card's", width, installs)
		}
		if dir := os.Getenv("NAV_SHOTS"); dir != "" {
			nuitest.SavePNG(t, filepath.Join(dir, fmt.Sprintf("ext-narrow-%d.png", width)), tt.Image())
		}
		a.Close()
		b.Close()
	}
}
