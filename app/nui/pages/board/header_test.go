package board

import (
	"context"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"

	"github.com/egoist/mygo/ui"
)

// The board's toolbar floats over the top of its section: the columns and
// the timeline start below it, at 1000 wide as at 1440 (at 1000 the
// columns' cards scrolled under it), in both languages.
func TestToolbarCoversNoCards(t *testing.T) {
	t.Cleanup(func() {
		client.SetLanguage("en", true)
		nui.SetLang("en")
	})
	for _, lang := range []string{"en", "zh"} {
		for _, v := range []struct{ view, first string }{{"columns", "Needs you"}, {"timeline", "Paddock"}} {
			for _, wd := range []int{1000, 1440} {
				client.SetLanguage(lang, lang != "zh")
				nui.SetLang(lang)
				m := sample.New(false)
				backend := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
				app := nui.New(backend, nui.Options{Start: "/board?view=" + v.view, Sync: true})
				app.SaveSettings(func(s *nui.Settings) { s.Language = lang })
				tt := ui.NewTester(app.View, wd, 800)
				for range 6 {
					tt.Frame()
				}
				bar, ok := tt.Find(nui.T("Board"))
				first, ok2 := tt.Find(nui.T(v.first))
				if !ok || !ok2 {
					t.Fatalf("%s %s %d: no bar or no %q: %q", lang, v.view, wd, v.first, tt.Texts())
				}
				if bar.H > barH+1 {
					t.Errorf("%s %s %d: the bar grew to %v", lang, v.view, wd, bar.H)
				}
				if first.Y < bar.Y+bar.H {
					t.Errorf("%s %s %d: %q at %+v is under the bar %+v", lang, v.view, wd, v.first, first, bar)
				}
				if v.view == "columns" {
					// Scrolled up, a card goes out of sight at the bar's
					// lower edge, not under the bar (what is found is
					// clipped to what shows).
					tt.Scroll(first.X+20, 400, 0, 150)
					for range 3 {
						tt.Frame()
					}
					title := ""
					ws, _ := m.Workspace(context.Background())
					for _, tk := range ws.Tasks {
						if tk.ID == "t-passkey" {
							title = tk.Title
						}
					}
					card, ok := tt.Find(title)
					if !ok {
						t.Fatalf("%s %d: no card: %q", lang, wd, tt.Texts())
					}
					if card.Y < bar.Y+bar.H-0.5 {
						t.Errorf("%s %d: scrolled, the card at %+v shows under the bar %+v", lang, wd, card, bar)
					}
				}
				app.Close()
				backend.Close()
			}
		}
	}
}
