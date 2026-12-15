package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// pillLang shows the app in lang for the test.
func pillLang(t *testing.T, lang string) {
	nui.SetLang(lang)
	client.SetLanguage(lang, lang == "en")
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
}

// composerWidth is the composer's width in the window: its message field's.
func composerWidth(t *testing.T, tt *ui.Tester, name string) []float32 {
	t.Helper()
	var ws []float32
	for _, x := range tt.AccessAll() {
		if x.Name == name {
			ws = append(ws, x.Bounds.W)
		}
	}
	return ws
}

// The composer's pills never cut their text: where it does not fit they
// show their icons, the program's first and the model's last, at any
// width and in either language, alone or in columns.
func TestComposerPillsWhole(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		for _, s := range []struct {
			win  int
			open []string
		}{
			{440, nil},  // a composer about 370: the model by its icon too
			{590, nil},  // about 520 (no sidebar)
			{660, nil},  // about 590
			{770, nil},  // about 700
			{1440, nil}, // wide
			{1440, []string{"a-backend"}},
			{1600, []string{"a-backend"}},
			{1200, []string{"a-backend"}},
		} {
			// -short: TestComposerPillsSweep checks the widths between.
			if testing.Short() && (s.win == 660 || s.win == 770 || s.win == 1200 || s.win == 1600) {
				continue
			}
			t.Run(fmt.Sprintf("%s-%d-%d", lang, s.win, len(s.open)+1), func(t *testing.T) {
				pillLang(t, lang)
				a, _ := newAppOn(t, idle, "/session/a-lead", false)
				tt := ui.NewTester(a.View, s.win, 900)
				frames(tt, 3)
				for _, id := range s.open {
					nui.OpenBeside(a, id)
					frames(tt, 3)
				}
				frames(tt, 3)
				ids := append([]string{"a-lead"}, s.open...)
				for _, id := range ids {
					if pageStateOf(a).pillsCut[id] {
						t.Errorf("%s's pills cut, composer fields %v", id, composerWidth(t, tt, nui.T("Send a message")))
					}
				}
				if s.win == 1440 && len(s.open) == 0 && (!tt.HasText("Claude Code") || !tt.HasText(nui.T("Ask before changes"))) {
					t.Errorf("a wide composer's pills lost their text: %q", tt.Texts())
				}
				if s.win > 440 && !tt.HasText("Claude Opus 5.5") {
					t.Errorf("the model's name went: %q", tt.Texts())
				}
			})
		}
	}
}

// As the window narrows a pixel at a time, alone and in two columns, no
// pill's text is cut once the composer has settled.
func TestComposerPillsSweep(t *testing.T) {
	step := 1 // every width: about a minute and a half
	if testing.Short() {
		step = 13
	}
	for _, lang := range []string{"en", "zh"} {
		t.Run(lang, func(t *testing.T) {
			pillLang(t, lang)
			a, _ := newAppOn(t, idle, "/session/a-lead", false)
			tt := ui.NewTester(a.View, 900, 900)
			frames(tt, 3)
			check := func(ids ...string) {
				t.Helper()
				for _, id := range ids {
					if pageStateOf(a).pillsCut[id] {
						t.Errorf("%s's pills cut, composer fields %v", id, composerWidth(t, tt, nui.T("Send a message")))
					}
				}
			}
			for w := 820; w >= 440; w -= step {
				tt.SetSize(w, 900)
				frames(tt, 3)
				check("a-lead")
			}
			nui.OpenBeside(a, "a-backend")
			for w := 1700; w >= 1100; w -= 2 * step {
				tt.SetSize(w, 900)
				frames(tt, 3)
				check("a-lead", "a-backend")
			}
		})
	}
}

// Pictures of the composer's pills in Chinese for a look (PILL_SHOTS=dir).
func TestComposerPillShots(t *testing.T) {
	dir := os.Getenv("PILL_SHOTS")
	if dir == "" {
		t.Skip("PILL_SHOTS not set")
	}
	for _, s := range []struct {
		name string
		win  int
		open []string
	}{
		{"composer-520", 590, nil},
		{"composer-590", 660, nil},
		{"composer-700", 770, nil},
		{"composer-wide", 1440, nil},
		{"cols-1440", 1440, []string{"a-backend"}},
		{"cols-1200", 1200, []string{"a-backend"}},
	} {
		t.Run(s.name, func(t *testing.T) {
			pillLang(t, "zh")
			a, _ := newAppOn(t, idle, "/session/a-lead", false)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			tt := ui.NewTester(a.View, s.win, 900)
			tt.SetScale(2)
			frames(tt, 3)
			for _, id := range s.open {
				nui.OpenBeside(a, id)
				frames(tt, 3)
			}
			frames(tt, 6)
			nuitest.SavePNG(t, filepath.Join(dir, s.name+".png"), tt.Image())
		})
	}
}

// A phone's composer row never has two controls over each other, least of
// all while the agent works and a draft waits (Stop, Queue and its chevron
// beside the pills): the pills keep their width, and those the row has no
// room for are in the "…" menu, where they still work.
func TestPhonePillsApart(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		for _, wide := range []int{375, 402, 440} {
			t.Run(fmt.Sprintf("%s-%d", lang, wide), func(t *testing.T) {
				pillLang(t, lang)
				a, m := newApp(t, "/session/a-backend", true)
				m.SetTurnTime(time.Minute)
				tt := ui.NewTester(a.PhoneView("/session/a-backend"), wide, 812)
				frames(tt, 3)
				row := func(when string) []ui.AccessInfo {
					t.Helper()
					at, ok := tt.Find(nui.T("Program"))
					if !ok {
						t.Fatalf("%s: no composer row in %q", when, tt.Texts())
					}
					mid := at.Y + at.H/2
					var in []ui.AccessInfo
					for _, e := range tt.AccessAll() {
						if e.Role != ui.RoleButton && e.Role != ui.RoleMenuButton || e.Bounds.W <= 0 {
							continue
						}
						if e.Bounds.Y < mid && mid < e.Bounds.Y+e.Bounds.H {
							in = append(in, e)
						}
					}
					for i, x := range in {
						if x.Bounds.X < 0 || x.Bounds.X+x.Bounds.W > float32(wide) {
							t.Errorf("%s: %q at %v is off a screen %d wide", when, x.Name, x.Bounds, wide)
						}
						for _, y := range in[i+1:] {
							if x.Bounds.X < y.Bounds.X+y.Bounds.W && y.Bounds.X < x.Bounds.X+x.Bounds.W {
								t.Errorf("%s: %q at %v is over %q at %v", when, x.Name, x.Bounds, y.Name, y.Bounds)
							}
						}
					}
					return in
				}
				has := func(in []ui.AccessInfo, name string) bool {
					for _, e := range in {
						if e.Name == name {
							return true
						}
					}
					return false
				}
				idleRow := row("idle")
				if wide >= 375 && !has(idleRow, nui.T("Ask before changes")) {
					t.Errorf("an idle row %d wide lost its mode pill: %v", wide, idleRow)
				}
				if err := m.Prompt(t.Context(), "a-backend", client.PromptInput{Text: "first thing"}); err != nil {
					t.Fatal(err)
				}
				a.Reload("session:a-backend")
				frames(tt, 3)
				row("working")
				if err := tt.Click(nui.T("Send a message")); err != nil {
					t.Fatal(err)
				}
				tt.Type("and the docs")
				frames(tt, 4)
				in := row("working with a draft")
				for _, s := range []string{"Stop", "Queue", "More ways to send"} {
					if !has(in, nui.T(s)) {
						t.Errorf("no %q in the row: %v", s, in)
					}
				}
				// What left the row is in the "…" menu.
				if has(in, nui.T("Ask before changes")) {
					return
				}
				if err := tt.Click(nui.T("Agent options")); err != nil {
					t.Fatalf("the mode pill went and there is no … menu: %v", in)
				}
				frames(tt, 2)
				menu := strings.Join(tt.Menu(), "|")
				if !strings.Contains(menu, nui.T("Permission mode")) {
					t.Errorf("the … menu has no permission mode: %q", menu)
				}
			})
		}
	}
}
