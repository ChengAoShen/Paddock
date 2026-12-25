//go:build !js

package pagetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// The relay's room past its daily share: the devices page (and 我的 on
// a phone, with the same words) says the relay still works, a direct link is better, and when the
// count starts over; never that the relay stopped.
func TestRelayBusyText(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		a, b := newApp(t, "/devices")
		a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
		mockOf(t, b).SetRelayBusy(true)
		tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{})
		for range 4 {
			tt.Frame()
		}
		want := map[string]string{"zh": "仍能用", "en": "still working"}[lang]
		if !strings.Contains(strings.Join(tt.Texts(), "\n"), want) {
			t.Fatalf("%s: the devices page does not say the relay still works", lang)
		}
		if dir := os.Getenv("NUI_SHOTS"); dir != "" {
			tt.SetScale(2)
			tt.Frame()
			shot(t, tt, filepath.Join(dir, "relay-busy-devices-"+lang+".png"))
		}
	}
	if strings.Contains(nui.RelayBusy(), "{0}") {
		t.Fatal("the reset time is not filled in")
	}
}
