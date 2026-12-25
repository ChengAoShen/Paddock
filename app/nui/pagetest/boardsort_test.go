//go:build !js

package pagetest

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The board's sort shows its word whole wherever the bar gives it one:
// at 1440 wide in English it was cut to "Attent…" (the bar's measure ran
// short of the laid-out bar by more than its slack).
func TestBoardSortWordWhole(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		nui.SetLang(lang)
		client.SetLanguage(lang, true)
		widths := []int{1100, 1280, 1440, 1600, 1920}
		if testing.Short() {
			widths = []int{1100, 1440, 1920}
		}
		for _, w := range widths {
			a, _ := newApp(t, "/board")
			a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			tt := ui.NewTester(a.View, float32(w), 900)
			for range 3 {
				tt.Frame()
			}
			for _, word := range []string{nui.T("Attention"), nui.T("Needs attention first")} {
				r, ok := tt.Find(word)
				if !ok {
					continue
				}
				whole := ui.NewTester(func() {
					ui.Row().Children(func() { ui.Text(word).Style(style.FontSize(nui.FS), style.SingleLine(true)) })
				}, 800, 100)
				whole.Frame()
				n, _ := whole.Find(word)
				if r.W+0.5 < n.W {
					t.Errorf("%s %d: the sort's %q is %.0f of %.0f wide", lang, w, word, r.W, n.W)
				}
			}
		}
	}
	nui.SetLang("en")
}
