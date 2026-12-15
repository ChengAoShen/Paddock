package library

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// extShot is a picture of the Extensions page: its window, language,
// appearance, the sample's catalog state, and what
// is done on the page before it is taken.
type extShot struct {
	name     string
	w, h     int
	lang     string
	dark     bool
	phone    bool
	scale    float32
	prep     func(m *sample.Mock)
	skillMD  string // a SKILL.md for the preview, in place of the sample's
	act      func(tt *ui.Tester)
	start    string
	noSettle bool // taken before the catalog answers
}

// Pictures of the Extensions page, in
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
	// A real SKILL.md for the preview picture (EXT_SKILLMD: a file, e.g.
	// one fetched by a dev Hub); the sample's is made from the catalog.
	realMD := ""
	if f := os.Getenv("EXT_SKILLMD"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		realMD = string(b)
	}
	// The looks: the Skills and MCP tabs, whole, in each.
	for _, lang := range []string{"zh", "en"} {
		for _, dark := range []bool{false, true} {
			for _, w := range []int{1440, 1000} {
				if lang == "en" && (dark || w == 1000) {
					continue // English: light, wide
				}
				shots = append(shots, extShot{name: "rows-skills", lang: lang, dark: dark, w: w, h: 2600, scale: 1})
			}
		}
	}
	shots = append(shots,
		extShot{name: "rows-mcp", lang: "zh", w: 1440, h: 2600, scale: 1, act: tab("MCP")},
		extShot{name: "top", lang: "zh", w: 1440, h: 900},
		extShot{name: "top", lang: "zh", dark: true, w: 1440, h: 900},
	)
	slow := func(m *sample.Mock) { m.SetCatalogState(false, false, time.Hour, 0) }
	offline := func(m *sample.Mock) { m.SetCatalogState(true, false, 0, 0) }
	fail := func(m *sample.Mock) { m.SetCatalogState(false, true, 0, 0) }
	longInstall := func(m *sample.Mock) { m.SetCatalogState(false, false, 0, time.Hour) }
	quick := func(m *sample.Mock) { m.SetCatalogState(false, false, 0, 0) }
	pill := func(tt *ui.Tester) { tt.Click(nui.T("Install")) }
	for _, lang := range []string{"zh", "en"} {
		shots = append(shots,
			extShot{name: "loading", lang: lang, w: 1440, h: 700, prep: slow, noSettle: true},
			extShot{name: "offline", lang: lang, w: 1440, h: 900, prep: offline},
			extShot{name: "unavailable", lang: lang, w: 1440, h: 700, prep: fail},
			extShot{name: "see-all", lang: lang, w: 1440, h: 1000, act: then(tab("MCP"), func(tt *ui.Tester) { tt.Click(nui.T("See all")) })},
			extShot{name: "search", lang: lang, w: 1440, h: 900, act: search("figma")},
			extShot{name: "search-none", lang: lang, w: 1440, h: 700, act: search("zzqx")},
			extShot{name: "installed-tab", lang: lang, w: 1440, h: 1000, act: tab("Installed")},
			extShot{name: "detail-collection", lang: lang, w: 1440, h: 1000, act: open("superpowers")},
			extShot{name: "detail-risk", lang: lang, w: 1440, h: 1000, act: open("impeccable")},
			extShot{name: "detail-mcp-oauth", lang: lang, w: 1440, h: 1000, act: open("Notion")},
			extShot{name: "detail-update", lang: lang, w: 1440, h: 1000, act: open("humanizer")},
			extShot{name: "detail-skill-nc", lang: lang, w: 1000, h: 800, act: open("scientific-figure-making")},
			extShot{name: "one-click-installing", lang: lang, w: 1440, h: 700, prep: longInstall, act: then(search("diagram-design"), pill)},
			extShot{name: "one-click-undo", lang: lang, w: 1440, h: 700, prep: quick, act: then(search("diagram-design"), pill, func(tt *ui.Tester) { waitFor(tt, nui.T("Undo")) })},
			extShot{name: "phone", lang: lang, phone: true, w: 390, h: 844},
			extShot{name: "phone-detail", lang: lang, phone: true, w: 390, h: 844, act: open("Playwright")},
			extShot{name: "installed-sources", lang: lang, w: 1440, h: 900, act: tab("Installed")},
			extShot{name: "installed-update", lang: lang, w: 1440, h: 900, act: then(tab("Installed"), func(tt *ui.Tester) { tt.Click(nui.T("Update available")) })},
			extShot{name: "phone-installed", lang: lang, phone: true, w: 390, h: 844, act: tab("Installed")},
			extShot{name: "install-error", lang: lang, w: 1440, h: 900, prep: func(m *sample.Mock) { m.SetCatalogTrouble(false, "offline") },
				act: then(search("diagram-design"), pill, func(tt *ui.Tester) {
					waitFor(tt, nui.T("Could not reach GitHub to download it. Check the network (or the proxy in Settings) and try again."))
				})},
			extShot{name: "phone-install-error", lang: lang, phone: true, w: 390, h: 844, prep: func(m *sample.Mock) { m.SetCatalogTrouble(false, "repo-gone") },
				act: then(search("diagram-design"), pill, func(tt *ui.Tester) { waitFor(tt, nui.T("Its repository is gone or private now.")) })},
			extShot{name: "old-hub", lang: lang, w: 1440, h: 600, prep: func(m *sample.Mock) { m.SetCatalogTrouble(true, "") }},
			extShot{name: "detail-skillmd", lang: lang, w: 1440, h: 1000, skillMD: realMD, act: open("scientific-figure-making")},
			extShot{name: "phone-skillmd", lang: lang, phone: true, w: 390, h: 844, skillMD: realMD, act: open("scientific-figure-making")},
		)
		for _, dark := range []bool{false, true} {
			shots = append(shots,
				extShot{name: "detail-skill-nc", lang: lang, dark: dark, w: 1440, h: 1000, act: open("scientific-figure-making")},
				extShot{name: "detail-mcp-secret", lang: lang, dark: dark, w: 1440, h: 1000, act: open("Framelink Figma")},
			)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	only := os.Getenv("EXT_SHOTS_ONLY")
	for _, s := range shots {
		if only != "" && !strings.HasPrefix(s.name, only) && !strings.Contains(","+only+",", ","+s.name+",") {
			continue
		}
		nui.SetLang(s.lang)
		client.SetLanguage(s.lang, s.lang != "zh")
		m := sample.New(false)
		m.SetCatalogState(false, false, 0, 0)
		if s.prep != nil {
			s.prep(m)
		}
		var src client.Source = m
		if s.skillMD != "" {
			src = withSkillMD{m, s.skillMD}
		}
		b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test", Phone: s.phone, NoSampleChip: s.phone})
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

// withSkillMD is the sample with one SKILL.md for every preview.
type withSkillMD struct {
	*sample.Mock
	md string
}

func (w withSkillMD) SkillMD(context.Context, string, string) (string, error) { return w.md, nil }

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
