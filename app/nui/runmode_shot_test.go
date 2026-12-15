package nui_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	_ "paddock/app/nui/pages/all"
)

// Pictures of Claude Code's settings with its run mode (运行方式), in
// English and Chinese: NUI_SHOTS=dir go test ./nui -run TestRunModeShots.
func TestRunModeShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	defer func() {
		nui.SetLang("en")
		client.SetLanguage("en", true)
	}()
	for _, lang := range []string{"en", "zh"} {
		client.SetLanguage(lang, false)
		nui.SetLang(lang)
		b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: "/agents", Sync: true})
		a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
		tt := ui.NewTester(a.View, 1440, 1100)
		for range 4 {
			tt.Frame()
		}
		if err := tt.Click(nui.T("Defaults")); err != nil {
			t.Fatal(err)
		}
		for range 4 {
			tt.Frame()
		}
		if !tt.HasText(nui.T("Run mode")) {
			t.Fatalf("%s: no run mode shown", lang)
		}
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, "runmode-"+lang+".png"), tt.Image())
		a.Close()
		b.Close()
	}
}
