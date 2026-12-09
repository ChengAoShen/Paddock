package session

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// allowOnce answers the first approval card in sight with Allow once.
func allowOnce(t *testing.T, tt *ui.Tester) {
	if err := tt.Click(nui.T("Allow once")); err != nil {
		t.Fatal(err)
	}
}

// Pictures in Chinese for a look (COL_SHOTS=dir): one conversation, two
// columns in a 1440 window, four scrolled, the plan's list open, the
// header's ⋯, an approval waiting (its card, the line pointing to it) and
// answered, in one column and in two.
func TestColumnShots(t *testing.T) {
	dir := os.Getenv("COL_SHOTS")
	if dir == "" {
		t.Skip("COL_SHOTS not set")
	}
	for _, s := range []struct {
		name  string
		start string
		w     int
		open  []string
		do    func(t *testing.T, tt *ui.Tester)
	}{
		{"one", "a-lead", 1440, nil, nil},
		{"two", "a-lead", 1440, []string{"a-backend"}, nil},
		{"four", "a-lead", 1440, []string{"a-backend", "a-frontend", "a-review"}, func(t *testing.T, tt *ui.Tester) {
			// Focus the second: the row scrolls back, the last cut.
			tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
			tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
			frames(tt, 30)
		}},
		{"bar-start", "a-lead", 1440, []string{"a-backend", "a-frontend", "a-review", "a-docs", "a-ci"}, func(t *testing.T, tt *ui.Tester) {
			for range 5 {
				tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
			}
			frames(tt, 40)
		}},
		{"bar-middle", "a-lead", 1440, []string{"a-backend", "a-frontend", "a-review", "a-docs", "a-ci"}, func(t *testing.T, tt *ui.Tester) {
			for range 3 {
				tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
			}
			frames(tt, 40)
		}},
		{"bar-end", "a-lead", 1440, []string{"a-backend", "a-frontend", "a-review", "a-docs", "a-ci"}, func(t *testing.T, tt *ui.Tester) { frames(tt, 40) }},
		{"plan-open", "a-lead", 1440, nil, func(t *testing.T, tt *ui.Tester) {
			for _, x := range tt.AccessAll() {
				if strings.HasPrefix(x.Name, nui.T("Plan")+" ") {
					tt.ClickAt(x.Bounds.X+20, x.Bounds.Y+x.Bounds.H/2)
					return
				}
			}
			t.Fatalf("no plan line: %q", tt.Texts())
		}},
		{"menu", "a-lead", 1440, []string{"a-backend"}, func(t *testing.T, tt *ui.Tester) {
			// The menu is the system's, not in the picture: its lines go to
			// menu.txt.
			if err := tt.Click(nui.T("More")); err != nil {
				t.Fatal(err)
			}
			frames(tt, 2)
			if err := os.WriteFile(filepath.Join(dir, "menu.txt"), []byte(strings.Join(tt.Menu(), "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"approval", "a-backend", 1440, nil, nil},
		{"approval-answered", "a-backend", 1440, nil, allowOnce},
		{"approval-two", "a-lead", 1440, []string{"a-backend"}, nil},
		{"approval-two-answered", "a-lead", 1440, []string{"a-backend"}, allowOnce},
	} {
		t.Run(s.name, func(t *testing.T) {
			nui.SetLang("zh")
			client.Language, client.EnglishRoles = "zh", false
			t.Cleanup(func() { nui.SetLang("en"); client.Language, client.EnglishRoles = "en", true })
			a, _ := newApp(t, "/session/"+s.start, false)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			tt := ui.NewTester(a.View, s.w, 900)
			tt.SetScale(2)
			frames(tt, 3)
			for _, id := range s.open {
				nui.OpenBeside(a, id)
				frames(tt, 3)
			}
			if s.do != nil {
				s.do(t, tt)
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
