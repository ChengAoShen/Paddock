package session

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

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

// rowWhole fails unless every composer's row is whole: its buttons side by
// side, none over another nor past the composer.
func rowWhole(t *testing.T, tt *ui.Tester, id, field string) {
	t.Helper()
	all := tt.AccessAll()
	for _, f := range all {
		if f.Name != field || f.Role != ui.RoleTextField || f.UnclippedBounds.W == 0 {
			continue
		}
		b := f.UnclippedBounds
		var in []ui.AccessInfo
		for _, x := range all {
			r := x.UnclippedBounds
			if (x.Role == ui.RoleButton || x.Role == ui.RoleMenuButton) && r.W > 0 && r.X+r.W/2 > b.X-20 && r.X+r.W/2 < b.X+b.W+20 && r.Y >= b.Y+b.H && r.Y < b.Y+b.H+40 {
				in = append(in, x)
			}
		}
		if len(in) < 3 {
			t.Errorf("%s: %d buttons in the row under %v", id, len(in), b)
		}
		for i, x := range in {
			r := x.UnclippedBounds
			if r.X+r.W > b.X+b.W+1 {
				t.Errorf("%s: %q at %v is past its composer %v", id, x.Name, r, b)
			}
			for _, y := range in[i+1:] {
				if o := y.UnclippedBounds; r.X+.5 < o.X+o.W && o.X+.5 < r.X+r.W {
					t.Errorf("%s: %q at %v is over %q at %v", id, x.Name, r, y.Name, o)
				}
			}
		}
	}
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
				tt := window(t, a.View, float32(s.win), 900)
				frames(tt, 3)
				for _, id := range s.open {
					nui.OpenBeside(a, id)
					frames(tt, 3)
				}
				frames(tt, 3)
				ids := append([]string{"a-lead"}, s.open...)
				for _, id := range ids {
					rowWhole(t, tt, id, nui.T("Send a message"))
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
			tt := window(t, a.View, 900, 900)
			frames(tt, 3)
			check := func(ids ...string) {
				t.Helper()
				for _, id := range ids {
					rowWhole(t, tt, id, nui.T("Send a message"))
				}
			}
			for w := 820; w >= 440; w -= step {
				tt.Resize(float32(w), 900)
				frames(tt, 3)
				check("a-lead")
			}
			nui.OpenBeside(a, "a-backend")
			for w := 1700; w >= 1100; w -= 2 * step {
				tt.Resize(float32(w), 900)
				frames(tt, 3)
				check("a-backend")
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
			tt := window(t, a.View, float32(s.win), 900)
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
