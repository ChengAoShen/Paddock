//go:build !js

package pagetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
)

func TestConversationsListAndFilter(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/sessions")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"Conversations", "Import external conversations", "Not archived", "Archived", "Project"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	// The sample's newest conversation moved a minute ago: in the first
	// minutes after midnight that was yesterday.
	y, m, d := time.Now().Date()
	if time.Since(time.Date(y, m, d, 0, 0, 0, 0, time.Local)) < 10*time.Minute {
		if !tt.HasText("Today") && !tt.HasText("Yesterday") {
			t.Errorf("no day group in %q", tt.Texts())
		}
	} else if !tt.HasText("Today") {
		t.Errorf("no %q in %q", "Today", tt.Texts())
	}
	if !strings.Contains(strings.Join(tt.Texts(), "|"), "conversations") {
		t.Errorf("no count: %q", tt.Texts())
	}
	// The import dialog lists the sample's histories.
	if err := tt.Click("Import external conversations"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Cancel") {
		t.Errorf("no import dialog: %q", tt.Texts())
	}
}

// TestListShots renders the lists' pages: NUI_SHOTS=<dir> go test ./nui -run TestListShots.
func TestListShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, tc := range []struct {
		name, path, lang string
		dark             bool
		w, h             int
		setup            func(a *nui.App)
	}{
		{"conversations-light", "/sessions", "en", false, 1440, 900, nil},
		{"conversations-dark", "/sessions", "en", true, 1440, 900, nil},
		{"conversations-zh", "/sessions", "zh", false, 1440, 900, nil},
		{"conversations-narrow", "/sessions", "en", false, 1100, 800, nil},
		{"deliverables-light", "/deliverables", "en", false, 1440, 900, nil},
		{"deliverables-md-light", "/deliverables/d-notes", "en", false, 1440, 900, nil},
		{"deliverables-img-dark", "/deliverables/d-shot", "en", true, 1440, 900, nil},
		{"deliverables-zh", "/deliverables", "zh", true, 1440, 900, nil},
		{"onboarding-light", "/onboarding", "en", false, 1440, 900, nil},
		{"palette-light", "/settings", "en", false, 1440, 900, func(a *nui.App) { a.OpenPalette() }},
		{"rail-dark", "/settings", "en", true, 1440, 900, func(a *nui.App) { a.ToggleNav() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newApp(t, tc.path)
			a.SaveSettings(func(s *nui.Settings) { s.Language = tc.lang })
			tt := ui.NewTesterWith(a.View, float32(tc.w), float32(tc.h), ui.TesterOptions{Dark: tc.dark})
			tt.SetScale(2)
			tt.Frame()
			if tc.setup != nil {
				tc.setup(a)
			}
			tt.Frame()
			tt.Frame()
			shot(t, tt, filepath.Join(dir, "native-"+tc.name+".png"))
		})
	}
	for _, tc := range []struct{ name, path, lang string }{
		{"phone-me", "/me", "en"}, {"phone-me-zh", "/me", "zh"}, {"phone-conversations", "/sessions", "en"},
		{"phone-onboarding", "/onboarding", "en"}, {"phone-deliverables", "/deliverables", "en"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newApp(t, tc.path)
			a.SaveSettings(func(s *nui.Settings) { s.Language = tc.lang })
			tt := ui.NewTester(a.PhoneView(tc.path), 390, 844)
			tt.SetScale(2)
			tt.Frame()
			tt.Frame()
			shot(t, tt, filepath.Join(dir, "native-"+tc.name+".png"))
		})
	}
}

// With nothing paired (a release build's empty source), Me says so.
func TestMeNotPaired(t *testing.T) {
	nui.SetLang("en")
	b := nui.NewSourceBackend(sample.NewEmpty(), nui.Platform{Phone: true, ShellVersion: "test"})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/me", Sync: true})
	defer a.Close()
	tt := ui.NewTester(a.PhoneView("/me"), 390, 844)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Not paired with a Hub yet") {
		t.Errorf("no empty state: %q", tt.Texts())
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		tt.SetScale(2)
		tt.Frame()
		shot(t, tt, filepath.Join(dir, "native-phone-me-empty.png"))
	}
}

// A sidebar row's menu and a board card's menu share the one Delete…
// confirm: the agent is gone from the workspace afterwards.
func TestDeleteFromSidebarAndBoard(t *testing.T) {
	nui.SetLang("en")
	has := func(a *nui.App, name string) bool {
		for _, ag := range a.Workspace().Agents {
			if ag.Name == name {
				return true
			}
		}
		return false
	}
	// The sidebar row, a graph node and a column card (these two names
	// are on the board only, not in the sidebar).
	for _, c := range []struct{ from, layout, name string }{
		{"/settings", "", "Explore"}, {"/board", "", "Pricing C"}, {"/board", "Columns", "Pricing C"}} {
		from := c.from + " " + c.layout
		a, _ := newApp(t, c.from)
		// tall enough that the graph's first view has Pricing C (the
		// sample lead's background task makes its tree taller)
		tt := ui.NewTester(a.View, 1440, 1100)
		tt.Frame()
		if c.layout != "" {
			if err := tt.Click(c.layout); err != nil {
				t.Fatalf("%s: %v", from, err)
			}
			tt.Frame()
		}
		if !has(a, c.name) {
			t.Fatalf("the sample has no %s", c.name)
		}
		if err := tt.RightClick(c.name); err != nil {
			t.Fatalf("%s: %v", from, err)
		}
		tt.Frame()
		if err := tt.Click("Delete…"); err != nil {
			t.Fatalf("%s: %v; menu %q", from, err, tt.Menu())
		}
		tt.Frame()
		// The dialog's button is the last one named Delete (Settings has
		// its own "Delete" buttons behind the dialog).
		var confirm *ui.AccessInfo
		for _, x := range tt.AccessAll() {
			if x.Role == ui.RoleButton && x.Name == "Delete" {
				confirm = &x
			}
		}
		if confirm == nil {
			t.Fatalf("%s: no confirm button; %q", from, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: confirm.Bounds.X + confirm.Bounds.W/2, Y: confirm.Bounds.Y + confirm.Bounds.H/2})
		for i := 0; i < 100 && has(a, c.name); i++ { // the action runs off the main thread
			tt.Frame()
			time.Sleep(10 * time.Millisecond)
		}
		if has(a, c.name) {
			t.Logf("%q", tt.Texts())
			t.Errorf("%s: %s is still in the workspace", from, c.name)
		}
	}
}
