package nui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/newmenu"
)

// TestPolishPhoneShots draws every phone tab, every page under 我的, a
// conversation and the sheets they open, at two phone sizes and a
// tablet's, for the phone polish pass beside the prototype's phone pages:
//
//	NUI_SHOTS=<dir> go test ./nui -run TestPolishPhoneShots
//
// NUI_SHOTS_ONLY limits it to the shots whose name holds it, and
// NUI_SHOTS_SIZE to one size ("390", "360", "768").
func TestPolishPhoneShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	only, size := os.Getenv("NUI_SHOTS_ONLY"), os.Getenv("NUI_SHOTS_SIZE")
	click := func(labels ...string) func(tt *ui.Tester) {
		return func(tt *ui.Tester) {
			for _, l := range labels {
				if f, arg, ok := strings.Cut(l, "|"); ok {
					l = nui.T(f, nui.T(arg))
				} else {
					l = nui.T(l)
				}
				if err := tt.Click(l); err != nil {
					t.Logf("click %q: %v", l, err)
				}
				for range 3 {
					tt.Frame()
				}
			}
		}
	}
	scroll := func(dy float32) func(tt *ui.Tester) {
		return func(tt *ui.Tester) {
			tt.Scroll(180, 400, 0, dy)
		}
	}
	type pshot struct {
		name, path string
		act        func(tt *ui.Tester)
		setup      func(a *nui.App)
	}
	shots := []pshot{
		{name: "home", path: "/home"},
		{name: "home-2", path: "/home", act: scroll(700)},
		{name: "board", path: "/board"},
		{name: "board-new", path: "/board", act: click("New team")},
		{name: "board-new-conv", path: "/board", act: click("New team", "New conversation")},
		{name: "board-new-more", path: "/board", act: click("New team", "New conversation", "More options")},
		{name: "board-new-more-2", path: "/board", act: func(tt *ui.Tester) {
			click("New team", "New conversation", "More options")(tt)
			scroll(600)(tt)
		}},
		{name: "board-new-more-info", path: "/board", act: click("New team", "New conversation", "More options", "About {0}|Team")},
		{name: "board-new-tpl", path: "/board", setup: func(a *nui.App) {
			newmenu.SaveTemplate(a, "前后端结对", []newmenu.TemplateAgent{{Member: client.Member{Program: "claude"}}, {Member: client.Member{Program: "codex"}}}, nil)
		}, act: click("New team", "New conversation", "More options", "No template", "前后端结对", "更多: 前后端结对")},
		{name: "settings-info", path: "/settings?section=agents", act: func(tt *ui.Tester) {
			scroll(250)(tt)
			click("About {0}|A teammate finished and its branch merged cleanly")(tt)
		}},
		{name: "board-filters", path: "/board", act: click("Filters")},
		{name: "board-graph", path: "/board?view=graph"},
		{name: "sessions", path: "/sessions"},
		{name: "plan", path: "/plan"},
		{name: "plan-rules", path: "/plan?tab=rules"},
		{name: "plan-new", path: "/plan", act: click("New plan")},
		{name: "me", path: "/me"},
		{name: "quotas", path: "/quotas"},
		{name: "quotas-2", path: "/quotas", act: scroll(700)},
		{name: "routing", path: "/routing"},
		{name: "routing-2", path: "/routing", act: scroll(700)},
		{name: "agents", path: "/agents"},
		{name: "devices", path: "/devices"},
		{name: "library", path: "/library"},
		{name: "deliverables", path: "/deliverables"},
		{name: "settings", path: "/settings"},
		{name: "settings-general", path: "/settings?section=general"},
		{name: "settings-general-2", path: "/settings?section=general", act: scroll(700)},
		{name: "settings-agents", path: "/settings?section=agents"},
		{name: "settings-agents-2", path: "/settings?section=agents", act: scroll(700)},
		{name: "settings-agents-3", path: "/settings?section=agents", act: scroll(1400)},
		{name: "settings-bot", path: "/settings?section=bot"},
		{name: "settings-network", path: "/settings?section=network"},
		{name: "settings-storage", path: "/settings?section=storage"},
		{name: "settings-about", path: "/settings?section=about"},
		{name: "session", path: "/session/a-backend"},
		{name: "session-more", path: "/session/a-backend", act: click("More")},
		{name: "session-more-2", path: "/session/a-backend", act: func(tt *ui.Tester) {
			click("More")(tt)
			scroll(600)(tt)
		}},
	}
	sizes := []struct {
		key  string
		w, h int
	}{{"390", 390, 844}, {"360", 360, 780}, {"768", 768, 1024}}
	for _, sz := range sizes {
		if size != "" && sz.key != size {
			continue
		}
		if err := os.MkdirAll(filepath.Join(dir, sz.key), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, s := range shots {
			if only != "" && !strings.Contains(s.name, only) {
				continue
			}
			t.Run(fmt.Sprintf("%s-%s", sz.key, s.name), func(t *testing.T) {
				nui.SetLang("zh")
				client.SetLanguage("zh", false)
				t.Cleanup(func() { client.SetLanguage("en", true); nui.SetLang("en") })
				m := client.NewMock(false)
				m.SetSecretary(true)
				pl := nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test", SystemLanguage: "zh"}
				b := nui.NewSourceBackend(m, pl)
				defer b.Close()
				st := b.Settings()
				st.Language = "zh"
				st.Theme = "light"
				b.SaveSettings(st)
				a := nui.New(b, nui.Options{Start: s.path, Sync: true})
				defer a.Close()
				if s.setup != nil {
					s.setup(a)
				}
				tt := ui.NewTesterWith(a.PhoneView(s.path), sz.w, sz.h, ui.TesterOptions{})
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
				shot(t, tt, filepath.Join(dir, sz.key, s.name+".png"))
			})
		}
	}
}
