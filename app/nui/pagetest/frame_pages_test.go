//go:build !js

package pagetest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

func TestToggleSavesSetting(t *testing.T) {
	nui.SetLang("en")
	a, b := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 2200) // tall enough for Privacy below Network and Diagnostics
	tt.Frame()
	before := b.Settings().Notify.Done
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "A task finished")
	if !ok {
		t.Fatalf("no notification switch: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	if b.Settings().Notify.Done == before {
		t.Errorf("notify.done still %v after clicking its switch", before)
	}
}

// TestShots renders the frame and Settings to PNGs, for design reviews:
// NUI_SHOTS=<dir> go test ./nui -run TestShots.
func TestShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, tc := range []struct {
		name, path, lang string
		dark             bool
		w, h             int
	}{
		{"settings-light", "/settings", "en", false, 1440, 900},
		{"settings-dark", "/settings", "en", true, 1440, 900},
		{"settings-zh-dark", "/settings", "zh", true, 1440, 900},
		{"settings-rail-light", "/settings", "en", false, 1100, 800},
		{"library-light", "/library", "en", false, 1440, 900},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newApp(t, tc.path)
			a.SaveSettings(func(s *nui.Settings) { s.Language = tc.lang })
			tt := ui.NewTesterWith(a.View, float32(tc.w), float32(tc.h), ui.TesterOptions{Dark: tc.dark})
			tt.SetScale(2)
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, "native-"+tc.name+".png"), tt.Image())
		})
	}
}
