package board

import (
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The right panel's tabs keep their words whole ("Team messages" was cut
// to "Team"), at the panel's narrowest too; they stay left of the fold
// button. With the secretary on, the panel has no tab of its (SPEC-界面
// §3: Approvals · Team messages only).
func TestAsideTabsKeepTheirWords(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		for _, aw := range []float32{300, 340, 380} {
			m := sample.New(false)
			m.SetSecretary(true)
			a, _ := nuitest.App(t, m, lang, "/board")
			stateOf(a).asideW.Set(aw)
			tt := nuitest.Window(t, a.View, 1440, 900)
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
			each := float32(5.5) // Latin letters at 12: 5.5 and more each
			if lang == "zh" {
				each = 12
			}
			if need := float32(len([]rune(word)))*each + 4; tab.W < need {
				t.Errorf("%s %v: the team messages' tab is %v wide, its word needs %v", lang, aw, tab.W, need)
			}
			if tab.X+tab.W > fold.X+1 || apr.X+apr.W > tab.X+1 {
				t.Errorf("%s %v: the tabs overlap: approvals %+v, messages %+v, fold %+v", lang, aw, apr, tab, fold)
			}
		}
	}
}
