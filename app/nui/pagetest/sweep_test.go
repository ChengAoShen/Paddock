//go:build !js

package pagetest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// TestSweepShots renders every page in light, dark and Chinese at 1080
// and 1440, and the phone tabs, for a consistency review:
// NUI_SHOTS=<dir> go test ./nui -run TestSweepShots.
func TestSweepShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	pages := []string{"/board?view=columns", "/board?view=timeline", "/sessions", "/session/a-backend", "/quotas", "/routing",
		"/agents", "/devices", "/library", "/deliverables", "/deliverables/d-notes", "/settings", "/onboarding",
		"/quotas?add=1"} // a sheet over the page: its scrim
	for _, path := range pages {
		for _, v := range []struct {
			name, lang string
			dark       bool
			w, h       int
		}{
			{"light-1440", "en", false, 1440, 900}, {"dark-1440", "en", true, 1440, 900},
			{"zh-1080", "zh", false, 1080, 800}, {"zh-dark-1080", "zh", true, 1080, 800},
		} {
			name := strings.NewReplacer("/", "-", "?view=", "-", "?add=1", "-dialog").Replace(strings.TrimPrefix(path, "/")) + "-" + v.name
			t.Run(name, func(t *testing.T) {
				a, _ := newApp(t, path)
				a.SaveSettings(func(s *nui.Settings) { s.Language = v.lang })
				tt := ui.NewTesterWith(a.View, float32(v.w), float32(v.h), ui.TesterOptions{Dark: v.dark})
				tt.SetScale(2)
				for range 4 {
					tt.Frame()
				}
				shot(t, tt, filepath.Join(dir, "sweep-"+name+".png"))
			})
		}
	}
	// The board's toolbar on narrow windows (the drawer's button in it).
	for _, w := range []int{1000, 900, 820, 760} {
		for _, lang := range []string{"en", "zh"} {
			name := fmt.Sprintf("board-narrow-%d-%s", w, lang)
			t.Run(name, func(t *testing.T) {
				a, _ := newApp(t, "/board?view=columns")
				a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
				tt := ui.NewTesterWith(a.View, float32(w), 760, ui.TesterOptions{})
				tt.SetScale(2)
				for range 4 {
					tt.Frame()
				}
				shot(t, tt, filepath.Join(dir, "sweep-"+name+".png"))
			})
		}
	}
	for _, path := range []string{"/board", "/sessions", "/quotas", "/me", "/session/a-backend"} {
		for _, lang := range []string{"en", "zh"} {
			name := "phone-" + strings.ReplaceAll(strings.TrimPrefix(path, "/"), "/", "-") + "-" + lang
			t.Run(name, func(t *testing.T) {
				a, _ := newApp(t, path)
				a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
				tt := ui.NewTesterWith(a.PhoneView(path), 402, 874, ui.TesterOptions{Dark: lang == "zh"})
				tt.SetScale(2)
				for range 4 {
					tt.Frame()
				}
				shot(t, tt, filepath.Join(dir, "sweep-"+name+".png"))
			})
		}
	}
}
