package nui_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/pages/session"
)

// TestPolishShots renders, in Chinese, every page with a title at 1440,
// 1000 and 650 wide (the sidebar open), and the phone's Secretary, board
// and an extension's detail, for the polish pass:
//
//	POLISH_SHOTS=<dir> go test ./nui -run TestPolishShots -count=1
//
// POLISH_ONLY=<part of a name> renders some.
func TestPolishShots(t *testing.T) {
	dir := os.Getenv("POLISH_SHOTS")
	if dir == "" {
		t.Skip("POLISH_SHOTS not set")
	}
	only := os.Getenv("POLISH_ONLY")
	defer func() { nui.SetLang("en"); client.SetLanguage("en", true) }()
	os.MkdirAll(dir, 0o755)
	type pshot struct {
		name, path string
		w, h       int
		phone, nav bool
		act        func(*ui.Tester)
	}
	var shots []pshot
	for _, p := range headPages {
		name := strings.NewReplacer("/", "", "?", "-", "=", "-").Replace(p)
		for _, w := range []int{1440, 1000} {
			shots = append(shots, pshot{name: name + "-" + strconv.Itoa(w), path: p, w: w, h: 900})
		}
		shots = append(shots, pshot{name: name + "-650-nav", path: p, w: 650, h: 900, nav: true})
	}
	shots = append(shots,
		pshot{name: "library-1280", path: "/library", w: 1280, h: 900},
		pshot{name: "routing-650-nav-tall", path: "/routing", w: 650, h: 2600, nav: true},
		pshot{name: "sessions-650-nav-tall", path: "/sessions", w: 650, h: 2000, nav: true},
		pshot{name: "phone-secretary", path: "/session/" + sample.MockSecretaryID, w: 402, h: 874, phone: true},
		pshot{name: "phone-board", path: "/board", w: 402, h: 874, phone: true},
		pshot{name: "phone-ext-detail", path: "/library", w: 390, h: 844, phone: true, act: func(tt *ui.Tester) { tt.Click("Playwright") }},
		pshot{name: "phone-ext-detail-superpowers", path: "/library", w: 390, h: 844, phone: true, act: func(tt *ui.Tester) { tt.Click("superpowers") }},
		pshot{name: "library-installed-1440", path: "/library?tab=installed", w: 1440, h: 900},
	)
	for _, s := range shots {
		if only != "" && !strings.Contains(s.name, only) {
			continue
		}
		nui.SetLang("zh")
		client.SetLanguage("zh", false)
		m := sample.New(false)
		m.SetSecretary(true)
		m.SetCatalogState(false, false, 0, 0)
		pl := nui.Platform{Sample: true, ShellVersion: "test", SystemLanguage: "zh"}
		if s.phone {
			pl = nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test", SystemLanguage: "zh"}
		}
		b := nui.NewSourceBackend(m, pl)
		st := b.Settings()
		st.Language = "zh"
		st.Theme = "light"
		b.SaveSettings(st)
		a := nui.New(b, nui.Options{Start: s.path, Sync: true})
		view := a.View
		if s.phone {
			view = a.PhoneView(s.path)
		}
		tt := ui.NewTesterWith(view, s.w, s.h, ui.TesterOptions{})
		for range 4 {
			tt.Frame()
		}
		if s.nav && !tt.HasText(nui.T("Hide sidebar")) {
			a.ToggleNav()
		}
		if s.act != nil {
			for range 3 {
				tt.Frame()
			}
			s.act(tt)
		}
		for range 4 {
			tt.Frame()
		}
		tt.SetScale(2)
		tt.Frame()
		shot(t, tt, filepath.Join(dir, s.name+".png"))
		a.Close()
		b.Close()
	}
	_ = session.SetTopAlign
}
