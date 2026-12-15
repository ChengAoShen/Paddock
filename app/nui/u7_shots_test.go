package nui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// TestU7PhoneShots draws every phone tab (and the pages under 我的) at an
// iPhone's width, for the side-by-side with the prototype's phone pages.
//
//	NUI_SHOTS=<dir> go test ./nui -run TestU7PhoneShots
func TestU7PhoneShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	only := os.Getenv("NUI_SHOTS_ONLY")
	type pshot struct {
		name, path string
		secOff     bool
		act        func(tt *ui.Tester)
	}
	shots := []pshot{
		{name: "phone-home", path: "/home"},
		{name: "phone-home-off", path: "/home", secOff: true},
		{name: "phone-home-2", path: "/home", act: func(tt *ui.Tester) { tt.Scroll(196, 500, 0, 700) }},
		{name: "phone-board", path: "/board"},
		{name: "phone-board-new", path: "/board", act: func(tt *ui.Tester) { tt.Click(nui.T("New team")) }},
		{name: "phone-board-filters", path: "/board", act: func(tt *ui.Tester) { tt.Click(nui.T("Filters")) }},
		{name: "phone-board-timeline", path: "/board?view=timeline"},
		{name: "phone-board-columns", path: "/board?view=columns"},
		{name: "phone-sessions", path: "/sessions"},
		{name: "phone-plan", path: "/plan"},
		{name: "phone-plan-rules", path: "/plan?tab=rules"},
		{name: "phone-plan-new", path: "/plan", act: func(tt *ui.Tester) { tt.Click(nui.T("New")) }},
		{name: "phone-me", path: "/me"},
		{name: "phone-quotas", path: "/quotas"},
		{name: "phone-routing", path: "/routing"},
		{name: "phone-session", path: "/session/a-backend"},
		{name: "phone-session-short", path: "/session/a-review"},
		{name: "phone-session-flaky", path: "/session/a-flaky"},
		{name: "phone-secretary", path: "/session/" + sample.MockSecretaryID},
	}
	for _, s := range shots {
		if only != "" && !strings.Contains(s.name, only) {
			continue
		}
		t.Run(s.name, func(t *testing.T) {
			nui.SetLang("zh")
			client.SetLanguage("zh", false)
			t.Cleanup(func() { client.SetLanguage("en", true); nui.SetLang("en") })
			m := sample.New(false)
			m.SetSecretary(!s.secOff)
			pl := nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test", SystemLanguage: "zh"}
			b := nui.NewSourceBackend(m, pl)
			defer b.Close()
			st := b.Settings()
			st.Language = "zh"
			st.Theme = "light"
			b.SaveSettings(st)
			a := nui.New(b, nui.Options{Start: s.path, Sync: true})
			defer a.Close()
			tt := ui.NewTesterWith(a.PhoneView(s.path), 390, 844, ui.TesterOptions{})
			for range 4 {
				tt.Frame()
			}
			if s.act != nil {
				s.act(tt)
				for range 4 {
					tt.Frame()
				}
			}
			tt.SetScale(2)
			tt.Frame()
			shot(t, tt, filepath.Join(dir, s.name+".png"))
		})
	}
}
