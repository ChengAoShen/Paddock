//go:build !js

package pagetest

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// -short measures each page in one language, alternating.
func TestMainPageButtonGeometry(t *testing.T) {
	defer nui.SetLang("en")
	nui.InspectMissingIcon = func(name, variant string) {
		t.Errorf("rendered Glyph(%q, %q) could not resolve", name, variant)
	}
	defer func() { nui.InspectMissingIcon = nil }()
	desktop := []string{"/board", "/board?view=timeline", "/sessions", "/session/a-backend", "/quotas", "/routing", "/agents", "/devices", "/library", "/deliverables", "/settings", "/plan", "/onboarding"}
	phone := []string{"/board", "/sessions", "/session/a-backend", "/quotas", "/me"}
	for _, lang := range []string{"en", "zh"} {
		for _, layout := range []struct {
			name  string
			pages []string
		}{{"desktop", desktop}, {"phone", phone}} {
			for i, path := range layout.pages {
				if testing.Short() && (i%2 == 0) != (lang == "en") {
					continue
				}
				t.Run(fmt.Sprintf("%s/%s%s", lang, layout.name, path), func(t *testing.T) {
					a, _ := newApp(t, path)
					a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
					view, w, h := a.View, 1440, 900
					if layout.name == "phone" {
						view, w, h = a.PhoneView(path), 390, 844
					}
					type geometry struct {
						label              string
						button, icon, text ui.Rect
					}
					var buttons []*geometry
					nui.InspectButton = func(label string, button, icon, text ui.Element) {
						g := &geometry{label: label}
						buttons = append(buttons, g)
						button.Draw(func(_ *ui.Painter, r ui.Rect) { g.button = r })
						icon.Draw(func(_ *ui.Painter, r ui.Rect) { g.icon = r })
						text.Draw(func(_ *ui.Painter, r ui.Rect) { g.text = r })
					}
					defer func() { nui.InspectButton = nil }()
					tt := ui.NewTester(view, float32(w), float32(h))
					tt.MoveTo(ui.Point{X: -10, Y: -10})
					tt.Frame()
					for range 3 {
						tt.Frame()
					}
					// What only moved is not drawn again: draw it all, for rects
					// of one frame.
					tt.SetScale(2)
					tt.Image()
					checked := 0
					seen := map[ui.Rect]bool{}
					for _, g := range buttons {
						b := g.button
						if b.W <= 0 || b.H <= 0 || b.X < 0 || b.Y < 0 || b.X+b.W > float32(w) || b.Y+b.H > float32(h) || seen[b] {
							continue
						}
						seen[b] = true
						checked++
						for _, r := range []ui.Rect{g.icon, g.text} {
							if r.W > 0 && r.H > 0 && (r.X < b.X-1 || r.Y < b.Y-1 || r.X+r.W > b.X+b.W+1 || r.Y+r.H > b.Y+b.H+1) {
								t.Errorf("%q content %v overflows button %v", g.label, r, b)
							}
						}
					}
					if checked == 0 && layout.name == "desktop" && path != "/onboarding" {
						t.Error("no button rects measured")
					}
					t.Logf("checked %d button rects within the viewport", checked)
				})
			}
		}
	}
}
