package nui_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	_ "paddock/app/nui/pages/quotas"
	_ "paddock/app/nui/pages/routing"
)

// The resource pages (quotas, routing, agent programs, devices, the
// library) over the sample workspace.

func TestQuotasPage(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/quotas")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"Subscriptions & quotas", "Accounts", "Available", "Tokens today", "ChatGPT Pro", "Claude Max", "Type"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	a.Router.Push("/quotas?add=1")
	tt.Frame()
	if !tt.HasText("Add a subscription or API key") {
		t.Errorf("no add dialog: %q", tt.Texts())
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Router.Path() != "/quotas" {
		t.Errorf("path %q after Done", a.Router.Path())
	}
}

// shotCase is a screenshot of a page in a state.
type shotCase struct {
	name, path, lang string
	dark, phone      bool
	w, h             int
	do               func(t *testing.T, a *nui.App, tt *ui.Tester)
}

// resourceShots renders the resource pages to PNGs for comparing with the
// web: NUI_SHOTS=<dir> go test ./nui -run TestResourceShots.
func TestResourceShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	var cases []shotCase
	for _, pg := range []string{"quotas", "routing"} {
		cases = append(cases,
			shotCase{name: pg + "-light-1440", path: "/" + pg, lang: "en", w: 1440, h: 900},
			shotCase{name: pg + "-dark-1440", path: "/" + pg, lang: "en", dark: true, w: 1440, h: 900},
			shotCase{name: pg + "-zh-dark-1440", path: "/" + pg, lang: "zh", dark: true, w: 1440, h: 900},
			shotCase{name: pg + "-light-1080", path: "/" + pg, lang: "en", w: 1080, h: 800},
			shotCase{name: pg + "-zh-light-1080", path: "/" + pg, lang: "zh", w: 1080, h: 800},
			shotCase{name: pg + "-phone-dark", path: "/" + pg, lang: "en", dark: true, phone: true, w: 402, h: 874},
		)
	}
	cases = append(cases, extraShots...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newApp(t, tc.path)
			a.SaveSettings(func(s *nui.Settings) { s.Language = tc.lang })
			view := a.View
			if tc.phone {
				view = a.PhoneView(tc.path)
			}
			tt := ui.NewTesterWith(view, tc.w, tc.h, ui.TesterOptions{Dark: tc.dark})
			tt.SetScale(2)
			tt.Frame()
			tt.Frame()
			if tc.do != nil {
				tc.do(t, a, tt)
				tt.Frame()
				tt.Frame()
			}
			f, err := os.Create(filepath.Join(dir, "native-"+tc.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// extraShots are states beyond a page's first look: dialogs, editors.
var extraShots = []shotCase{
	{name: "quotas-add-light", path: "/quotas?add=1", lang: "en", w: 1440, h: 900},
	{name: "routing-tiers-light", path: "/routing", lang: "en", w: 1440, h: 900, do: func(t *testing.T, a *nui.App, tt *ui.Tester) {
		if err := tt.Click("Difficulty group"); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "quotas-add-phone", path: "/quotas?add=1", lang: "zh", dark: true, phone: true, w: 402, h: 874},
}
