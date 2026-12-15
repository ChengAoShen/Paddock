package session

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

// PLAN_SHOTS=dir: the Secretary Bot's plan confirm card at 1440, 1000
// and a phone's 393.
func TestPlanCardShots(t *testing.T) {
	dir := os.Getenv("PLAN_SHOTS")
	if dir == "" {
		t.Skip("PLAN_SHOTS not set")
	}
	for _, s := range []struct {
		name  string
		w, h  int
		phone bool
	}{{"card-1440", 1440, 1000, false}, {"card-1000", 1000, 1000, false}, {"card-phone", 393, 852, true}} {
		t.Run(s.name, func(t *testing.T) {
			path := "/session/" + sample.MockSecretaryID
			// The sample is made in the language set when it is made.
			nui.SetLang("zh")
			client.SetLanguage("zh", false)
			t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
			nui.SyncReads = true
			m := sample.New(false) // not newApp: it sets English
			m.SetSecretary(true)
			b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test", Phone: s.phone})
			t.Cleanup(func() { b.Close() })
			a := nui.New(b, nui.Options{Start: path, Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			view := a.View
			if s.phone {
				view = a.PhoneView(path)
			}
			tt := ui.NewTester(view, s.w, s.h)
			tt.SetScale(2)
			if s.phone {
				tt.SetInsets(47, 0, 34, 0)
			}
			frames(tt, 5)
			nuitest.SavePNG(t, filepath.Join(dir, "secretary-"+s.name+".png"), tt.Image())
		})
	}
}
