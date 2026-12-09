package session

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// pillLang shows the app in lang for the test.
func pillLang(t *testing.T, lang string) {
	nui.SetLang(lang)
	client.Language, client.EnglishRoles = lang, lang == "en"
	t.Cleanup(func() { nui.SetLang("en"); client.Language, client.EnglishRoles = "en", true })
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
					if pillsCut[id] {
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
					if pillsCut[id] {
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
			f, err := os.Create(filepath.Join(dir, s.name+".png"))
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
