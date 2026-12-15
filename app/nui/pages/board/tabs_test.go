package board

import (
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"

	"github.com/egoist/mygo/ui"
)

// The right panel's tabs keep their words whole ("Team messages" was cut
// to "Team"), at the panel's narrowest too; they stay left of the fold
// button. With the secretary on, the panel has no tab of its (SPEC-界面
// §3: Approvals · Team messages only).
func TestAsideTabsKeepTheirWords(t *testing.T) {
	t.Cleanup(func() {
		client.SetLanguage("en", true)
		nui.SetLang("en")
	})
	for _, lang := range []string{"en", "zh"} {
		for _, aw := range []float32{300, 340, 380} {
			client.SetLanguage(lang, lang != "zh")
			nui.SetLang(lang)
			m := sample.New(false)
			m.SetSecretary(true)
			backend := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
			app := nui.New(backend, nui.Options{Start: "/board", Sync: true})
			app.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			pageStateOf(app).st.asideW = aw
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
			if sec, ok := tt.Find(nui.T("Secretary Bot")); ok && sec.X >= apr.X-40 && sec.Y <= apr.Y+apr.H && sec.Y+sec.H >= apr.Y {
				t.Errorf("%s %v: the secretary still has a tab in the right panel at %+v", lang, aw, sec)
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
