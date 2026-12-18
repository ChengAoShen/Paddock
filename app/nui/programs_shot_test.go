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

// Pictures of the Agent programs page on the sample, in Chinese, as the
// draft of PLAN-0.0.23 E1 drew it (docs/DESIGN-界面-0.0.23.md 草稿一): the
// list and Claude Code's panel, with More open, another program's, a
// narrower window, and a phone's list and program pages.
// NUI_SHOTS=dir go test ./nui -run TestProgramsShots.
func TestProgramsShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	nui.SetLang("zh")
	client.SetLanguage("zh", false)
	defer func() { nui.SetLang("en"); client.SetLanguage("en", true) }()
	for _, tc := range []struct {
		name, path string
		phone      bool
		w, h       int
		act        string // a text to click first
	}{
		{"programs-1440", "/agents", false, 1440, 900, ""},
		{"programs-1440-more", "/agents", false, 1440, 1400, "更多"},
		{"programs-1440-opencode", "/agents?program=opencode", false, 1440, 900, ""},
		{"programs-1000", "/agents", false, 1000, 900, ""},
		{"programs-phone", "/agents", true, 390, 844, ""},
		{"programs-phone-claude", "/agents", true, 390, 844, "Claude Code"},
		{"programs-phone-opencode", "/agents?program=opencode", true, 390, 844, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
			defer b.Close()
			a := nui.New(b, nui.Options{Start: tc.path, Sync: true})
			defer a.Close()
			a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
			view, scale := a.View, float32(1)
			if tc.phone {
				view, scale = a.PhoneView(tc.path), 2
			}
			tt := ui.NewTester(view, tc.w, tc.h)
			tt.SetScale(scale)
			settle(tt)
			if tc.act != "" {
				if err := tt.Click(tc.act); err != nil {
					t.Fatal(err)
				}
				settle(tt)
			}
			nuitest.SavePNG(t, filepath.Join(dir, tc.name+".png"), tt.Image())
		})
	}
}
