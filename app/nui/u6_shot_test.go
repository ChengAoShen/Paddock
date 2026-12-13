package nui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// TestU6Shots draws the U6 pages in Chinese at 1440 and 1000: the
// conversation alone and split into two and three columns, the board and
// the resource pages. NUI_SHOTS=dir go test ./nui -run TestU6Shots.
func TestU6Shots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	only := os.Getenv("NUI_SHOTS_ONLY")
	type page struct {
		name, path string
		beside     []string
		click      string // a button to press before the shot (its English label)
	}
	pages := []page{
		{"session", "/session/a-backend", nil, ""},
		{"session-split2", "/session/a-lead", []string{"a-backend"}, ""},
		{"session-split3", "/session/a-lead", []string{"a-backend", "a-review"}, ""},
		{"session-menu", "/session/a-lead", nil, "More"},
		{"session-menu-codex", "/session/a-backend", nil, "More"},
		{"board", "/board", nil, ""},
		{"home", "/home", nil, ""},
		{"agents", "/agents", nil, ""},
		{"library", "/library", nil, ""},
		{"deliverables", "/deliverables", nil, ""},
		{"devices", "/devices", nil, ""},
		{"browser", "/library/browser", nil, ""},
	}
	for _, p := range pages {
		if only != "" && !strings.Contains(p.name, only) {
			continue
		}
		for _, w := range []int{1440, 1000} {
			name := p.name + "-" + map[int]string{1440: "1440", 1000: "1000"}[w]
			t.Run(name, func(t *testing.T) {
				nui.SetLang("zh")
				t.Cleanup(func() { nui.SetLang("en") })
				a, _ := newApp(t, p.path)
				a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
				tt := ui.NewTesterWith(a.View, w, 900, ui.TesterOptions{})
				tt.SetScale(2)
				for range 4 {
					tt.Frame()
				}
				for _, id := range p.beside {
					nui.OpenBeside(a, id)
					for range 20 {
						tt.Advance(30 * time.Millisecond)
						tt.Frame()
					}
				}
				if p.click != "" {
					if err := tt.Click(nui.T(p.click)); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					tt.Frame()
				}
				shot(t, tt, filepath.Join(dir, name+".png"))
			})
		}
	}
}
