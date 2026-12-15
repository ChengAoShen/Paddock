package nui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// TestPageShots renders the desktop pages in Chinese at 1440 and 1000 and
// in English at 1440, for the small-things pass:
// NUI_SHOTS=<dir> go test ./nui -run TestPageShots.
func TestPageShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	only := os.Getenv("NUI_SHOTS_ONLY")
	pages := []string{"/home", "/devices", "/devices?area=phones", "/library", "/library?tab=official", "/library/browser", "/sessions", "/plan", "/settings", "/session/a-backend", "/session/secretary", "/quotas", "/routing", "/reports"}
	for _, path := range pages {
		if only != "" && !strings.Contains(path, only) {
			continue
		}
		for _, v := range []struct {
			name, lang string
			w, h       int
		}{{"zh-1440", "zh", 1440, 900}, {"zh-1000", "zh", 1000, 800}, {"en-1440", "en", 1440, 900}} {
			name := strings.NewReplacer("/", "-", "?", "-", "=", "-").Replace(strings.TrimPrefix(path, "/")) + "-" + v.name
			t.Run(name, func(t *testing.T) {
				a, b := newApp(t, path)
				a.SaveSettings(func(s *nui.Settings) { s.Language = v.lang })
				if path == "/session/secretary" || path == "/reports" {
					client.SetLanguage(v.lang, v.lang != "zh")
					t.Cleanup(func() { client.SetLanguage("en", true) })
					m := mockOf(t, b)
					m.SetSecretary(true)
					if path == "/session/secretary" {
						m.SetSecretaryActionSample()
					}
				}
				view := a.View
				if (path == "/home" || path == "/settings" || path == "/reports") && v.name == "zh-1440" {
					// The Overview's phone layout too (its own list).
					pt := ui.NewTesterWith(a.PhoneView(path), 393, 852, ui.TesterOptions{})
					pt.SetScale(2)
					for range 4 {
						pt.Frame()
					}
					head := strings.NewReplacer("/", "", "?", "-", "=", "-").Replace(path)
					shot(t, pt, filepath.Join(dir, head+"-zh-phone.png"))
					if path == "/settings" { // the list's later categories
						for i := 1; i <= 3; i++ {
							pt.Scroll(196, 500, 0, 700)
							for range 2 {
								pt.Frame()
							}
							shot(t, pt, filepath.Join(dir, head+"-zh-phone-"+string(rune('0'+i))+".png"))
						}
					}
				}
				tt := ui.NewTesterWith(view, v.w, v.h, ui.TesterOptions{})
				tt.SetScale(2)
				for range 4 {
					tt.Frame()
				}
				shot(t, tt, filepath.Join(dir, name+".png"))
				if path == "/settings" { // the page's lower sections
					for i := 1; i <= 3; i++ {
						tt.Scroll(1000, 500, 0, 600)
						for range 2 {
							tt.Frame()
						}
						shot(t, tt, filepath.Join(dir, name+"-"+string(rune('0'+i))+".png"))
					}
				}
			})
		}
	}
}
