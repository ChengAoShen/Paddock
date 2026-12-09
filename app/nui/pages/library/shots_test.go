package library

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// extShot is a picture of the Extensions page: its window, language,
// appearance, card look and detail, the sample's catalog state, and what
// is done on the page before it is taken.
type extShot struct {
	name     string
	w, h     int
	lang     string
	dark     bool
	look, as string
	phone    bool
	scale    float32
	prep     func(m *client.Mock)
	act      func(tt *ui.Tester)
	start    string
	noSettle bool // taken before the catalog answers
}

// Pictures of the Extensions page for the owner to choose a look from, in
// every state, Chinese and English, light and dark, 1440 and 1000 wide:
// EXT_SHOTS=dir go test ./nui/pages/library -run TestExtensionsShots.
func TestExtensionsShots(t *testing.T) {
	dir := os.Getenv("EXT_SHOTS")
	if dir == "" {
		t.Skip("EXT_SHOTS not set")
	}
	defer func() {
		nui.SetLang("en")
		client.SetLanguage("en", true)
		Look, DetailAs = "a", "sheet"
	}()
	search := func(q string) func(tt *ui.Tester) {
		return func(tt *ui.Tester) {
			tt.Click(nui.T("Search skills and MCP servers"))
			tt.Type(q)
		}
	}
	open := func(q string) func(tt *ui.Tester) {
		return func(tt *ui.Tester) {
			search(q)(tt)
			tt.Frame()
			if err := tt.Click(q); err != nil {
				t.Errorf("open %s: %v", q, err)
			}
		}
	}
	tab := func(name string) func(tt *ui.Tester) {
		return func(tt *ui.Tester) {
			if err := tt.Click(nui.T(name)); err != nil {
				t.Errorf("tab %s: %v", name, err)
			}
		}
	}
	then := func(fs ...func(tt *ui.Tester)) func(tt *ui.Tester) {
		return func(tt *ui.Tester) {
			for _, f := range fs {
				f(tt)
				tt.Frame()
			}
		}
	}
	var shots []extShot
	// The looks: the Skills and MCP tabs, whole, in each.
	for _, look := range []string{"a", "b", "c"} {
		for _, lang := range []string{"zh", "en"} {
			for _, dark := range []bool{false, true} {
				for _, w := range []int{1440, 1000} {
					if lang == "en" && (dark || w == 1000) {
						continue // English: light, wide
					}
					shots = append(shots, extShot{name: "rows-skills", look: look, lang: lang, dark: dark, w: w, h: 2600, scale: 1})
				}
			}
		}
		shots = append(shots, extShot{name: "rows-mcp", look: look, lang: "zh", w: 1440, h: 2600, scale: 1, act: tab("MCP")})
		shots = append(shots, extShot{name: "top", look: look, lang: "zh", w: 1440, h: 900})
		shots = append(shots, extShot{name: "top", look: look, lang: "zh", dark: true, w: 1440, h: 900})
	}
	// The states, in look A.
	slow := func(m *client.Mock) { m.SetCatalogState(false, false, time.Hour, 0) }
	offline := func(m *client.Mock) { m.SetCatalogState(true, false, 0, 0) }
	fail := func(m *client.Mock) { m.SetCatalogState(false, true, 0, 0) }
	longInstall := func(m *client.Mock) { m.SetCatalogState(false, false, 0, time.Hour) }
	for _, lang := range []string{"zh", "en"} {
		shots = append(shots,
			extShot{name: "loading", lang: lang, w: 1440, h: 700, prep: slow, noSettle: true},
			extShot{name: "offline", lang: lang, w: 1440, h: 900, prep: offline},
			extShot{name: "unavailable", lang: lang, w: 1440, h: 700, prep: fail},
			extShot{name: "see-all", lang: lang, w: 1440, h: 1000, act: then(tab("MCP"), func(tt *ui.Tester) { tt.Click(nui.T("See all")) })},
			extShot{name: "search", lang: lang, w: 1440, h: 900, act: search("figma")},
			extShot{name: "search-none", lang: lang, w: 1440, h: 700, act: search("zzqx")},
			extShot{name: "installed-tab", lang: lang, w: 1440, h: 1000, act: tab("Installed")},
		)
		for _, as := range []string{"sheet", "dialog"} {
			for _, dark := range []bool{false, true} {
				shots = append(shots,
					extShot{name: "detail-skill-nc", as: as, lang: lang, dark: dark, w: 1440, h: 1000, act: open("scientific-figure-making")},
					extShot{name: "detail-mcp-secret", as: as, lang: lang, dark: dark, w: 1440, h: 1000, act: open("tavily")},
				)
			}
			shots = append(shots,
				extShot{name: "detail-mcp-oauth", as: as, lang: lang, w: 1440, h: 1000, act: open("notion")},
				extShot{name: "detail-unsupported", as: as, lang: lang, w: 1440, h: 1000, act: open("talk-to-figma")},
				extShot{name: "detail-update", as: as, lang: lang, w: 1440, h: 1000, act: open("humanizer")},
				extShot{name: "detail-skill-nc", as: as, lang: lang, w: 1000, h: 800, act: open("scientific-figure-making")},
			)
		}
		shots = append(shots,
			extShot{name: "installing", lang: lang, w: 1440, h: 1000, prep: longInstall, act: then(open("diagram-design"), func(tt *ui.Tester) { tt.Click(nui.T("Install")) })},
			extShot{name: "installing-card", lang: lang, w: 1440, h: 900, prep: longInstall, act: then(open("diagram-design"), func(tt *ui.Tester) { tt.Click(nui.T("Install")) }, func(tt *ui.Tester) { tt.Key(0, ui.KeyEscape) })},
			extShot{name: "installed", lang: lang, w: 1440, h: 1000, act: then(open("diagram-design"), func(tt *ui.Tester) { tt.Click(nui.T("Install")) }, func(tt *ui.Tester) { waitFor(tt, nui.T("Remove")) })},
			extShot{name: "phone", lang: lang, phone: true, w: 390, h: 844},
			extShot{name: "phone-detail", lang: lang, phone: true, w: 390, h: 844, act: open("playwright")},
		)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, s := range shots {
		Look, DetailAs = "a", "sheet"
		if s.look != "" {
			Look = s.look
		}
		if s.as != "" {
			DetailAs = s.as
		}
		nui.SetLang(s.lang)
		client.SetLanguage(s.lang, s.lang != "zh")
		m := client.NewMock(false)
		m.SetCatalogState(false, false, 0, 0)
		if s.prep != nil {
			s.prep(m)
		}
		b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test", Phone: s.phone, NoSampleChip: s.phone})
		st := b.Settings()
		st.Language = s.lang
		if s.dark {
			st.Theme = "dark"
		} else {
			st.Theme = "light"
		}
		b.SaveSettings(st)
		start := s.start
		if start == "" {
			start = "/library"
		}
		a := nui.New(b, nui.Options{Start: start, Sync: !s.noSettle})
		var tt *ui.Tester
		if s.phone {
			tt = ui.NewTesterWith(a.PhoneView(start), s.w, s.h, ui.TesterOptions{})
		} else {
			tt = ui.NewTester(a.View, s.w, s.h)
		}
		for range 4 {
			tt.Frame()
		}
		if s.noSettle {
			// Not synchronous: the App's work from goroutines runs here,
			// between frames, until the workspace shows; the catalog
			// keeps waiting.
			var mu sync.Mutex
			var queue []func()
			a.Attach(func(fn func()) { mu.Lock(); queue = append(queue, fn); mu.Unlock() })
			for range 200 {
				mu.Lock()
				q := queue
				queue = nil
				mu.Unlock()
				for _, fn := range q {
					fn()
				}
				tt.Frame()
				if tt.HasText(nui.T("Reading the catalog…")) {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
		}
		if s.act != nil {
			s.act(tt)
			for range 3 {
				tt.Frame()
			}
		}
		scale := s.scale
		if scale == 0 {
			scale = 2
		}
		tt.SetScale(scale)
		tt.Frame()
		name := s.name
		if s.look != "" {
			name = "look" + s.look + "-" + name
		}
		if s.as != "" {
			name += "-" + s.as
		}
		theme := "light"
		if s.dark {
			theme = "dark"
		}
		file := name + "-" + s.lang + "-" + theme + "-" + itoa(s.w) + ".png"
		nuitest.SavePNG(t, filepath.Join(dir, file), tt.Image())
		a.Close()
		b.Close()
	}
}

// The card pill's states side by side, light and dark: Install, Install
// under the pointer, Update, Installing…, Installed, Unavailable, and the
// featured card's larger Install.
func TestInstallStatesShot(t *testing.T) {
	dir := os.Getenv("EXT_SHOTS")
	if dir == "" {
		t.Skip("EXT_SHOTS not set")
	}
	nui.SetLang("zh")
	defer nui.SetLang("en")
	for _, dark := range []bool{false, true} {
		view := func(c *ui.Context) {
			k := nui.Tok(c)
			bg := k.Ambient[0]
			ui.Column(c).Fill().Background(bg).Padding(20).Children(func() {
				nui.Card(c).Padding(16, 20).Children(func() {
					ui.Row(c).Gap(22).AlignItems(ui.End).Children(func() {
						for i, s := range []struct {
							cap   string
							state pillState
							big   bool
						}{{"安装", pillInstall, false}, {"悬停", pillInstall, false}, {"更新", pillUpdate, false}, {"安装中", pillBusy, false},
							{"已安装", pillDone, false}, {"不可用", pillOff, false}, {"大卡片", pillInstall, true}} {
							ui.Column(c.Key(i)).Gap(8).AlignItems(ui.Center).Children(func() {
								nui.Faint(c, s.cap)
								e := installPill(c, s.state, s.big)
								if s.cap == "悬停" {
									e.Background(k.Accent).TextColor(k.AccentFG)
								}
							})
						}
					})
				})
			})
		}
		tt := ui.NewTester(view, 820, 120)
		tt.SetDark(dark)
		tt.SetScale(2)
		tt.Frame()
		tt.Frame()
		name := "install-states-zh-light.png"
		if dark {
			name = "install-states-zh-dark.png"
		}
		nuitest.SavePNG(t, filepath.Join(dir, name), tt.Image())
	}
}

func waitFor(tt *ui.Tester, s string) {
	for range 200 {
		tt.Frame()
		if tt.HasText(s) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func itoa(n int) string {
	b := []byte{}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
