package quotas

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

// TestPopoverShots renders an account's popover (SUBS_SHOTS=<dir>): zh
// 1440, 1000 and the phone's sheet.
func TestPopoverShots(t *testing.T) {
	dir := os.Getenv("SUBS_SHOTS")
	if dir == "" {
		t.Skip("SUBS_SHOTS not set")
	}
	for _, s := range []struct {
		name  string
		w, h  int
		phone bool
	}{{"pop-1440", 1440, 1000, false}, {"pop-1000", 1000, 1000, false}, {"pop-phone", 393, 852, true}} {
		t.Run(s.name, func(t *testing.T) {
			client.SetLanguage("zh", false)
			nui.SyncReads = true
			t.Cleanup(func() { nui.SyncReads = false })
			b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, Phone: s.phone, ShellVersion: "test"})
			t.Cleanup(func() { b.Close() })
			a := nui.New(b, nui.Options{Start: "/quotas", Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			view := a.View
			if s.phone {
				view = a.PhoneView("/quotas")
			}
			tt := ui.NewTester(view, s.w, s.h)
			tt.SetScale(2)
			for range 4 {
				tt.Frame()
			}
			if err := tt.Click("ChatGPT Pro"); err != nil {
				t.Fatal(err)
			}
			for range 4 {
				tt.Frame()
			}
			for _, want := range []string{"优先级", "先用", "最后用", "续费", "暂停"} {
				if !tt.HasText(want) {
					t.Errorf("%s: no %q", s.name, want)
				}
			}
			nuitest.SavePNG(t, filepath.Join(dir, s.name+".png"), tt.Image())
		})
	}
}
