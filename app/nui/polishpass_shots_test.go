package nui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// TestPolishPassShots renders every desktop page of the 0.0.20 polish
// pass, with its menus, drawers and sheets open, in Chinese at 1440 and
// 1000 and in English at 1440, and the phone's at 390×844:
//
//	PASS_SHOTS=<dir> go test ./nui -run TestPolishPassShots -count=1
//
// PASS_ONLY=<part of a name> renders some.
func TestPolishPassShots(t *testing.T) {
	dir := os.Getenv("PASS_SHOTS")
	if dir == "" {
		t.Skip("PASS_SHOTS not set")
	}
	only := os.Getenv("PASS_ONLY")
	os.MkdirAll(dir, 0o755)
	type act func(a *nui.App, tt *ui.Tester) error
	click := func(labels ...string) act {
		return func(_ *nui.App, tt *ui.Tester) error {
			for _, l := range labels {
				if err := tt.Click(nui.T(l)); err != nil {
					return err
				}
				for range 3 {
					tt.Frame()
				}
			}
			return nil
		}
	}
	beside := func(ids ...string) act {
		return func(a *nui.App, tt *ui.Tester) error {
			for _, id := range ids {
				nui.OpenBeside(a, id)
				for range 20 {
					tt.Advance(30 * time.Millisecond)
					tt.Frame()
				}
			}
			return nil
		}
	}
	newMenu := func(more bool) act {
		return func(a *nui.App, tt *ui.Tester) error {
			a.OpenNew(nui.NewAt{})
			for range 3 {
				tt.Frame()
			}
			if err := tt.Click(nui.T("New conversation")); err != nil {
				return err
			}
			for range 3 {
				tt.Frame()
			}
			if more {
				return tt.Click(nui.T("More options"))
			}
			return nil
		}
	}
	// scrollClick scrolls the page down until label is in view, and
	// presses it.
	scrollClick := func(label func() string) act {
		return func(_ *nui.App, tt *ui.Tester) error {
			var err error
			for range 6 {
				if err = tt.Click(label()); err == nil {
					return nil
				}
				tt.Scroll(800, 450, 0, 500)
				for range 2 {
					tt.Frame()
				}
			}
			return err
		}
	}
	sheet := func(a *nui.App, tt *ui.Tester) error {
		if w := a.Workspace(); w != nil && len(w.Projects) > 0 {
			a.OpenProjectWorktrees(w.Projects[0])
		}
		return nil
	}
	type pshot struct {
		name, path string
		act        act
		scrolls    int // shots further down the page too
		phone      bool
	}
	shots := []pshot{
		{name: "home", path: "/home"},
		{name: "home-edit", path: "/home", act: click("Edit")},
		{name: "board-graph", path: "/board?view=graph"},
		{name: "board-timeline", path: "/board?view=timeline"},
		{name: "board-columns", path: "/board?view=columns"},
		{name: "session", path: "/session/a-backend"},
		{name: "session-split2", path: "/session/a-lead", act: beside("a-backend")},
		{name: "session-split3", path: "/session/a-lead", act: beside("a-backend", "a-review")},
		{name: "session-menu", path: "/session/a-backend", act: click("Agent options")},
		{name: "newmenu", path: "/home", act: func(a *nui.App, tt *ui.Tester) error { a.OpenNew(nui.NewAt{}); return nil }},
		{name: "newmenu-conv", path: "/home", act: newMenu(false)},
		{name: "newmenu-more", path: "/home", act: newMenu(true)},
		{name: "plan", path: "/plan"},
		{name: "plan-rules", path: "/plan?tab=rules"},
		{name: "plan-drawer", path: "/plan?new=1"},
		{name: "deliverables", path: "/deliverables"},
		{name: "quotas", path: "/quotas", scrolls: 1},
		{name: "routing", path: "/routing", scrolls: 2},
		{name: "routing-group", path: "/routing", act: scrollClick(func() string { return nui.T("Open {0}", "group/coding") })},
		{name: "library", path: "/library"},
		{name: "agents", path: "/agents", scrolls: 1},
		{name: "devices", path: "/devices", scrolls: 1},
		{name: "settings-general", path: "/settings?section=general", scrolls: 2},
		{name: "settings-agents", path: "/settings?section=agents", scrolls: 3},
		{name: "settings-bot", path: "/settings?section=bot"},
		{name: "settings-network", path: "/settings?section=network", scrolls: 2},
		{name: "settings-storage", path: "/settings?section=storage", scrolls: 2},
		{name: "settings-about", path: "/settings?section=about"},
		{name: "projectwt", path: "/board?view=graph", act: sheet},
	}
	for _, p := range []string{"/home", "/board", "/session/a-backend", "/plan", "/quotas", "/routing", "/me"} {
		shots = append(shots, pshot{name: "phone" + strings.ReplaceAll(p, "/", "-"), path: p, phone: true})
	}
	type variant struct {
		name, lang string
		w, h       int
	}
	desk := []variant{{"zh-1440", "zh", 1440, 900}, {"zh-1000", "zh", 1000, 800}, {"en-1440", "en", 1440, 900}}
	defer func() { nui.SetLang("en"); client.SetLanguage("en", true) }()
	for _, s := range shots {
		vs := desk
		if s.phone {
			vs = []variant{{"zh-390", "zh", 390, 844}}
		}
		for _, v := range vs {
			name := s.name + "-" + v.name
			if only != "" && !strings.Contains(name, only) {
				continue
			}
			t.Run(name, func(t *testing.T) {
				nui.SetLang(v.lang)
				client.SetLanguage(v.lang, v.lang != "zh")
				m := sample.New(false)
				m.SetSecretary(true)
				pl := nui.Platform{Sample: true, ShellVersion: "test", SystemLanguage: v.lang}
				if s.phone {
					pl = nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test", SystemLanguage: v.lang}
				}
				b := nui.NewSourceBackend(m, pl)
				st := b.Settings()
				st.Language, st.Theme = v.lang, "light"
				b.SaveSettings(st)
				a := nui.New(b, nui.Options{Start: s.path, Sync: true})
				defer func() { a.Close(); b.Close() }()
				view := a.View
				if s.phone {
					view = a.PhoneView(s.path)
				}
				tt := ui.NewTesterWith(view, v.w, v.h, ui.TesterOptions{})
				tt.SetScale(2)
				for range 4 {
					tt.Frame()
				}
				if s.act != nil {
					if err := s.act(a, tt); err != nil {
						t.Logf("%s: %v", name, err)
					}
				}
				for range 4 {
					tt.Frame()
				}
				shot(t, tt, filepath.Join(dir, name+".png"))
				for i := 1; i <= s.scrolls; i++ {
					tt.Scroll(float32(v.w)*0.6, float32(v.h)/2, 0, float32(v.h)*0.7)
					for range 2 {
						tt.Frame()
					}
					shot(t, tt, filepath.Join(dir, name+"-"+string(rune('0'+i))+".png"))
				}
			})
		}
	}
}
