//go:build !js

package pagetest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The website's phone demo (paddock-web with &phone: 375 × 708, no system
// bar, Platform.NoSampleChip) has no Sample chip, and each tab's first row
// fits: its button stays inside the page's right margin.
func TestWebPhoneDemoRow(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	for _, lang := range []string{"en", "zh"} {
		for _, noChip := range []bool{false, true} {
			if !noChip && dir == "" {
				continue // with the chip there is only the picture to take
			}
			nui.SetLang(lang)
			client.SetLanguage(lang, lang != "zh")
			mock := sample.New(true)
			mock.SetSecretary(true)
			b := nui.NewSourceBackend(mock, nui.Platform{Browser: true, Phone: true, Sample: true, ShellVersion: "web", SystemLanguage: lang, NoSampleChip: noChip})
			st := b.Settings()
			st.Theme = "dark"
			b.SaveSettings(st)
			a := nui.New(b, nui.Options{Start: "/board", Sync: true})
			for _, tab := range []struct{ path, button string }{{"/board", "New"}, {"/sessions", ""}, {"/quotas", "Add subscription"}, {"/me", ""}} {
				tt := ui.NewTesterWith(a.PhoneView(tab.path), 375, 708, ui.TesterOptions{})
				tt.SetScale(2)
				for range 4 {
					tt.Frame()
				}
				_, chip := tt.AccessByRole(ui.RoleButton, nui.T("Sample workspace"))
				if noChip && chip {
					t.Errorf("%s %s: the Sample chip shows in the website's phone demo", lang, tab.path)
				}
				if noChip && tab.button != "" {
					btn, ok := tt.AccessByRole(ui.RoleButton, nui.T(tab.button))
					if !ok {
						t.Fatalf("%s %s: no %q in %q", lang, tab.path, tab.button, tt.Texts())
					}
					if right := btn.Bounds.X + btn.Bounds.W; right > 375-16+0.5 {
						t.Errorf("%s %s: %q ends at %.1f, past the page's margin (%d)", lang, tab.path, tab.button, right, 375-16)
					}
				}
				if dir != "" {
					name := "webphone-" + lang + map[bool]string{false: "-chip", true: "-nochip"}[noChip] + "-" + filepath.Base(tab.path) + ".png"
					nuitest.SavePNG(t, filepath.Join(dir, name), tt.Image())
				}
			}
			a.Close()
			b.Close()
		}
	}
}
