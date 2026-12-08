package nui_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// The panel's tab row keeps its three tabs at the narrowest docked width,
// in English and Chinese, the secretary on or off.
func TestSecretaryTabsFitNarrow(t *testing.T) {
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false; nui.SetLang("en") })
	for _, lang := range []string{"en", "zh"} {
		for _, on := range []bool{false, true} {
			a, b := newApp(t, "/board?view=columns")
			a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			mockOf(t, b).SetSecretary(on)
			tt := ui.NewTester(a.View, 1180, 800)
			tt.Frame()
			tt.Frame()
			sec, ok1 := tt.Find(nui.T("Secretary"))
			msgs, ok2 := tt.Find(nui.T("Team messages"))
			if !ok1 || !ok2 || msgs.X+msgs.W > 1180 || sec.X+sec.W > msgs.X {
				t.Errorf("%s on=%v: tabs do not fit: %+v %+v", lang, on, sec, msgs)
			}
			if dir := os.Getenv("NUI_SHOTS"); dir != "" {
				name := "native-secretary-narrow-" + lang
				if on {
					name += "-on"
				}
				shot(t, tt, filepath.Join(dir, name+".png"))
			}
		}
	}
}
