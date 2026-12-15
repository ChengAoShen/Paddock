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
	"paddock/app/nui/pages/session"
)

// TestMaterialShots renders the pictures of the website, its docs and the
// README from the sample workspace (the release's materials; see
// site/README.md for where each goes):
//
//	MATERIAL_SHOTS=<dir> go test ./nui -run TestMaterialShots -count=1
//
// MATERIAL_ONLY=<part of a name> renders some. Each picture is written as
// <name>-<lang>.png at its scale; site/README.md says what is cut from it.
func TestMaterialShots(t *testing.T) {
	dir := os.Getenv("MATERIAL_SHOTS")
	if dir == "" {
		t.Skip("MATERIAL_SHOTS not set")
	}
	only := os.Getenv("MATERIAL_ONLY")
	defer func() { nui.SetLang("en"); client.SetLanguage("en", true) }()
	type matShot struct {
		name, path, theme string
		w, h              int
		scale             float32
		window            bool // the macOS window buttons, as the website's demo draws them
		phone             bool
		open              func(a *nui.App, w *client.Workspace) // a sheet or menu over the page
	}
	var shots []matShot
	// the website: all dark
	for _, s := range []struct{ name, path string }{
		{"site-board", "/board?view=graph"}, {"site-timeline", "/board?view=timeline"}, {"site-columns", "/board?view=columns"},
		{"site-routing", "/routing"}, {"site-extensions", "/library"},
	} {
		shots = append(shots, matShot{name: s.name, path: s.path, theme: "dark", w: 1440, h: 900, scale: 2, window: true})
	}
	for _, s := range []struct {
		name, path string
		open       func(a *nui.App, w *client.Workspace)
	}{
		{"docs-conversation", "/session/a-backend", nil}, {"docs-devices", "/devices", nil},
		{"docs-routing", "/routing", nil}, {"docs-plan", "/plan", nil}, {"docs-rules", "/plan?tab=rules", nil},
		{"docs-subscriptions", "/quotas", nil}, {"docs-extensions", "/library", nil},
		{"docs-overview", "/home", nil}, {"docs-worktrees", "/settings?section=agents", nil},
		// the "＋ New" menu, as the sidebar's ＋ opens it
		{"docs-newtask", "/board?view=graph", func(a *nui.App, _ *client.Workspace) { a.OpenNew(nui.NewAt{}) }},
		// a project's worktrees sheet (the project menu › Worktrees…)
		{"docs-projectwt", "/board?view=graph", func(a *nui.App, w *client.Workspace) {
			if w != nil && len(w.Projects) > 0 {
				a.OpenProjectWorktrees(w.Projects[0])
			}
		}},
	} {
		shots = append(shots, matShot{name: s.name, path: s.path, theme: "dark", w: 1440, h: 900, scale: 2, open: s.open})
	}
	shots = append(shots,
		matShot{name: "phone-board", path: "/board", theme: "dark", w: 402, h: 874, scale: 3, phone: true},
		matShot{name: "phone-secretary", path: "/session/" + sample.MockSecretaryID, theme: "dark", w: 402, h: 874, scale: 3, phone: true},
	)
	// the README: light (and the graph in dark too, for GitHub's dark mode)
	for _, s := range []struct{ name, path, theme string }{
		{"readme-board-light", "/board?view=graph", "light"}, {"readme-board-dark", "/board?view=graph", "dark"},
		{"readme-routing-light", "/routing", "light"}, {"readme-extensions-light", "/library", "light"},
	} {
		shots = append(shots, matShot{name: s.name, path: s.path, theme: s.theme, w: 1440, h: 900, scale: 1.5, window: true})
	}
	os.MkdirAll(dir, 0o755)
	for _, lang := range []string{"zh", "en"} {
		for _, s := range shots {
			if only != "" && !strings.Contains(s.name, only) {
				continue
			}
			if strings.HasPrefix(s.name, "readme-") && lang == "zh" {
				continue // both READMEs show the English pictures
			}
			nui.SetLang(lang)
			client.SetLanguage(lang, lang != "zh")
			m := sample.New(false)
			m.SetSecretary(true)
			m.SetCatalogState(false, false, 0, 0)
			nui.SyncReads = true
			pl := nui.Platform{Sample: true, ShellVersion: "test", SystemLanguage: lang, Browser: s.window}
			if s.phone {
				pl = nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test", SystemLanguage: lang}
			}
			b := nui.NewSourceBackend(m, pl)
			st := b.Settings()
			st.Language = lang
			st.Theme = s.theme
			b.SaveSettings(st)
			a := nui.New(b, nui.Options{Start: s.path, Sync: true})
			view := a.View
			if s.phone {
				view = a.PhoneView(s.path)
			}
			if strings.Contains(s.path, "secretary") {
				session.SetTopAlign(a, true) // the brief from its start
			}
			tt := ui.NewTesterWith(view, s.w, s.h, ui.TesterOptions{Dark: s.theme == "dark"})
			tt.SetScale(s.scale)
			for range 6 {
				tt.Frame()
			}
			if strings.Contains(s.path, "view=graph") { // the whole graph, as the page's Fit shows it
				if err := tt.Click(nui.T("Fit")); err != nil {
					t.Logf("fit: %v", err)
				}
				for range 6 {
					tt.Frame()
				}
			}
			if s.open != nil {
				s.open(a, a.Workspace())
				for range 6 {
					tt.Frame()
				}
			}
			tt.Move(-40, -40)
			tt.Advance(3 * time.Second)
			for range 6 {
				tt.Frame()
			}
			shot(t, tt, filepath.Join(dir, s.name+"-"+lang+".png"))
			session.SetTopAlign(a, false)
			a.Close()
			b.Close()
			nui.SyncReads = false
		}
	}
}
