package nui_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/all"
)

// newApp is the App over the sample workspace (standing still), loading
// synchronously so that a Tester sees the data at once.
func newApp(t *testing.T, start string) (*nui.App, *nui.SourceBackend) {
	t.Helper()
	client.Language, client.EnglishRoles = "en", true
	b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, b
}

func TestFrameShowsTheWorkspace(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	for _, s := range []string{"Team board", "Conversations", "Projects", "Machines", "Sample workspace", "Search", "Settings", "Appearance", "Accent color"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	// The sidebar goes to pages.
	if err := tt.Click("Library"); err != nil {
		t.Fatal(err)
	}
	if got := a.Router.Path(); got != "/library" {
		t.Errorf("path %q after clicking Library", got)
	}
	if !tt.HasText("Instructions") {
		t.Errorf("no library: %q", tt.Texts())
	}
	// Back returns to Settings.
	a.Router.Back()
	tt.Frame()
	if !tt.HasText("Appearance") {
		t.Errorf("back did not return to Settings: %q", tt.Texts())
	}
}

func TestSettingsChangeAndTranslate(t *testing.T) {
	nui.SetLang("en")
	a, b := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	if got := b.Settings().Theme; got != "dark" {
		t.Errorf("theme %q after clicking Dark", got)
	}
	// The language follows the setting at once: the frame speaks Chinese.
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	tt.Frame()
	if !tt.HasText("外观") || !tt.HasText("团队看板") {
		t.Errorf("not in Chinese: %q", tt.Texts())
	}
	if nui.T("{0} running", 3) != "3 个运行中" && nui.T("{0} running", 3) == "{0} running" {
		t.Errorf("T did not fill: %q", nui.T("{0} running", 3))
	}
	a.SaveSettings(func(s *nui.Settings) { s.Language = "en" })
	tt.Frame()
	if !tt.HasText("Appearance") {
		t.Errorf("not back in English: %q", tt.Texts())
	}
}

func TestToggleSavesSetting(t *testing.T) {
	nui.SetLang("en")
	a, b := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 1800) // tall enough for Privacy below Network
	tt.Frame()
	before := b.Settings().Mask
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "Mask secrets before they reach a vendor")
	if !ok {
		t.Fatalf("no privacy switch: %q", tt.Texts())
	}
	tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	if b.Settings().Mask == before {
		t.Errorf("mask still %v after clicking its switch", before)
	}
}

func TestT(t *testing.T) {
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if got := nui.T("Settings"); got != "设置" {
		t.Errorf("T(Settings) = %q", got)
	}
	if got := nui.T("Works once, expires {0}", "15:04"); got != "只能用一次，15:04 过期" {
		t.Errorf("T with an argument = %q", got)
	}
	if got := nui.T("A string nobody translated"); got != "A string nobody translated" {
		t.Errorf("untranslated = %q", got)
	}
	if got := nui.AgentdText("the zip is larger than 50 MiB"); got != "zip 大于 50 MiB" {
		t.Errorf("agentd pattern = %q", got)
	}
}

func TestIconsExist(t *testing.T) {
	for _, n := range []string{"board", "bubble", "chart", "routes", "photo.on.rectangle", "cpu", "books.vertical", "gearshape",
		"folder", "device", "chevron.left", "chevron.right", "chevron.down", "sidebar.left", "magnifyingglass", "check", "terminal"} {
		for _, v := range []string{"", "light", "fill"} {
			if nui.Glyph(n, v) == nil {
				t.Errorf("no icon %q %q", n, v)
			}
		}
	}
}

// TestShots renders the frame and Settings to PNGs, for design reviews:
// NUI_SHOTS=<dir> go test ./nui -run TestShots.
func TestShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, tc := range []struct {
		name, path, lang string
		dark             bool
		w, h             int
	}{
		{"settings-light", "/settings", "en", false, 1440, 900},
		{"settings-dark", "/settings", "en", true, 1440, 900},
		{"settings-zh-dark", "/settings", "zh", true, 1440, 900},
		{"settings-rail-light", "/settings", "en", false, 1100, 800},
		{"library-light", "/library", "en", false, 1440, 900},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newApp(t, tc.path)
			a.SaveSettings(func(s *nui.Settings) { s.Language = tc.lang })
			tt := ui.NewTesterWith(a.View, tc.w, tc.h, ui.TesterOptions{Dark: tc.dark})
			tt.SetScale(2)
			tt.Frame()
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
