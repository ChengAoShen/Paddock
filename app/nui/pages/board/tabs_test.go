package board

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"paddock/app/nui"
)

// The right panel's tabs keep their words whole ("Team messages" was cut
// to "Team"), at the panel's narrowest too and with the secretary's tab
// beside them; they stay left of the fold button.
func TestAsideTabsKeepTheirWords(t *testing.T) {
	was := st.asideW
	t.Cleanup(func() {
		st.asideW = was
		client.SetLanguage("en", true)
		nui.SetLang("en")
	})
	for _, lang := range []string{"en", "zh"} {
		for _, aw := range []float32{300, 340, 380} {
			client.SetLanguage(lang, lang != "zh")
			nui.SetLang(lang)
			m := client.NewMock(false)
			m.SetSecretary(true)
			backend := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
			app := nui.New(backend, nui.Options{Start: "/board", Sync: true})
			app.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			st.asideW = aw
			tt := ui.NewTester(app.View, 1440, 900)
			for range 6 {
				tt.Frame()
			}
			word := nui.T("Team messages")
			tab, ok := tt.Find(word)
			fold, ok2 := tt.Find(nui.T("Fold approvals and team messages"))
			apr, ok3 := tt.Find(nui.T("Approvals"))
			if !ok || !ok2 || !ok3 {
				t.Fatalf("%s %v: no tabs: %q", lang, aw, tt.Texts())
			}
			need := float32(len([]rune(word)))*5.5 + 2*tabPad // Latin letters at 13: 5.5 and more each
			if lang == "zh" {
				need = float32(len([]rune(word)))*13 + 2*tabPad
			}
			if tab.W < need {
				t.Errorf("%s %v: the team messages' tab is %v wide, its word needs %v", lang, aw, tab.W, need)
			}
			if tab.X+tab.W > fold.X+1 || apr.X+apr.W > tab.X+1 {
				t.Errorf("%s %v: the tabs overlap: approvals %+v, messages %+v, fold %+v", lang, aw, apr, tab, fold)
			}
			app.Close()
			backend.Close()
		}
	}
}
