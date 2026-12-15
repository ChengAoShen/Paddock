package nui_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// TestUI4Shots are the pictures of 0.0.22's interface finish (界面收尾),
// in Chinese at 1440, 1000 and a phone: NUI_SHOTS=<dir> go test ./nui -run
// TestUI4Shots. Devices with everything about devices on it (Machines:
// the machines, the Hubs this device reaches, the local network; Phones:
// pairing and the relay) and Settings › Network & privacy, now the proxy
// and masking only.
func TestUI4Shots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	nui.SetLang("zh")
	client.SetLanguage("zh", false)
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
	frames := func(tt *ui.Tester, n int) {
		for range n {
			tt.Frame()
		}
	}
	for _, page := range []struct {
		name, path string
		h          int
	}{
		{"devices", "/devices", 2000},
		{"devices-phones", "/devices?area=phones", 1100},
		{"settings-network", "/settings?section=network", 900},
	} {
		for _, w := range []int{1440, 1000} {
			t.Run(page.name+"-"+strconv.Itoa(w), func(t *testing.T) {
				b := &relayBackend{SourceBackend: nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"}), on: true}
				t.Cleanup(func() { b.Close() })
				a := nui.New(b, nui.Options{Start: page.path, Sync: true})
				t.Cleanup(a.Close)
				a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
				tt := ui.NewTesterWith(a.View, w, page.h, ui.TesterOptions{})
				tt.SetScale(2)
				frames(tt, 4)
				shot(t, tt, filepath.Join(dir, "ui4-"+page.name+"-zh-"+strconv.Itoa(w)+".png"))
			})
		}
	}
	t.Run("devices-phone", func(t *testing.T) {
		a, _ := newApp(t, "/devices")
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		pt := ui.NewTesterWith(a.PhoneView("/devices"), 393, 852, ui.TesterOptions{})
		pt.SetScale(2)
		frames(pt, 4)
		shot(t, pt, filepath.Join(dir, "ui4-devices-zh-phone.png"))
		for i := 1; i <= 3; i++ {
			pt.Scroll(196, 500, 0, 700)
			frames(pt, 2)
			shot(t, pt, filepath.Join(dir, "ui4-devices-zh-phone-"+strconv.Itoa(i)+".png"))
		}
	})
}
