//go:build !js

package pagetest

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

func newMenuApp(t *testing.T, start string) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, 1440, 1300)
	for range 3 {
		tt.Frame()
	}
	return a, tt
}

// Every way to start work opens the ＋ New panel over the page
// shown; none goes to a page of its own (the start page is gone).
func TestEntriesOpenNewMenu(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, a *nui.App, tt *ui.Tester)
	}{
		{"⌘N", func(t *testing.T, a *nui.App, tt *ui.Tester) { tt.Key(ui.Cmd, ui.KeyN) }},
		{"sidebar ＋", func(t *testing.T, a *nui.App, tt *ui.Tester) {
			if err := tt.Click("New project"); err != nil {
				t.Fatal(err)
			}
		}},
		{"palette", func(t *testing.T, a *nui.App, tt *ui.Tester) {
			tt.Key(ui.Cmd, ui.KeyK)
			tt.Frame()
			tt.Type("New…")
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
		}},
		{"project menu", func(t *testing.T, a *nui.App, tt *ui.Tester) {
			if err := tt.RightClick("Research"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click("Start agents in this project"); err != nil {
				t.Fatalf("%v: %q", err, tt.Menu())
			}
		}},
		{"add an agent", func(t *testing.T, a *nui.App, tt *ui.Tester) { nui.AddAgentUnder(a, "a-backend", ui.Rect{}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newMenuApp(t, "/settings")
			if tt.HasText("What to do") {
				t.Fatal("open before")
			}
			tc.do(t, a, tt)
			for range 3 {
				tt.Frame()
			}
			if p := a.Router.Path(); p != "/settings" {
				t.Fatalf("went to %q", p)
			}
			want := "What to do"
			switch tc.name {
			case "add an agent":
				want = "It works under Backend and reports to it"
			case "sidebar ＋":
				want = "Clone a git URL…" // New project alone
			case "project menu":
				if !inPanel(tt, "Research") {
					t.Errorf("not in the project: %q", tt.Texts())
				}
			}
			if !tt.HasText(want) {
				t.Fatalf("no %q: %q", want, tt.Texts())
			}
		})
	}
}

// inPanel tells whether the ＋ New panel says text.
func inPanel(tt *ui.Tester, text string) bool {
	p, _ := panelOf(tt)
	for _, x := range tt.AccessAll() {
		if b := x.Bounds; (x.Name == text || x.Value == text) && b.X >= p.X && b.Y > p.Y && b.X+b.W <= p.X+p.W && b.Y+b.H <= p.Y+p.H {
			return true
		}
	}
	return false
}

// newButtons are the buttons named New.
func newButtons(tt *ui.Tester) (out []ui.Rect) {
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleButton && x.Name == "New" {
			out = append(out, x.Bounds)
		}
	}
	return out
}

func panelOf(tt *ui.Tester) (ui.Rect, bool) {
	for _, x := range tt.AccessAll() {
		if x.Role != ui.RoleButton && x.Name == "New" {
			return x.UnclippedBounds, true
		}
	}
	return ui.Rect{}, false
}

// There is one New button, in the top bar, at the same place on every page;
// it opens the panel under it, in the project of the page shown, and
// closes it again. The welcome has none, nor a device that may only look.
func TestOneNewButton(t *testing.T) {
	var at ui.Rect
	for _, page := range []string{"/home", "/reports", "/board", "/board?view=timeline", "/board?view=columns", "/sessions", "/session/a-quota", "/plan",
		"/deliverables", "/quotas", "/routing", "/agents", "/library", "/devices", "/settings"} {
		_, tt := newMenuApp(t, page)
		l := newButtons(tt)
		if len(l) != 1 || l[0].Y > nui.BarH || at.W != 0 && l[0] != at {
			t.Errorf("%s: New at %v, want one at %v", page, l, at)
			continue
		}
		at = l[0]
		for range 2 {
			tt.ClickAt(ui.Point{X: at.X + at.W/2, Y: at.Y + at.H/2})
			settle(tt)
			p, ok := panelOf(tt)
			if !ok || p.Y < at.Y+at.H || p.Y > at.Y+at.H+10 || p.X+p.W < at.X+at.W/2 {
				t.Fatalf("%s: the panel at %v (%v), the button at %v", page, p, ok, at)
			}
			tt.ClickAt(ui.Point{X: at.X + at.W/2, Y: at.Y + at.H/2})
			settle(tt)
			if _, ok := panelOf(tt); ok {
				t.Fatalf("%s: a second press did not close the panel", page)
			}
		}
	}
	a, tt := newMenuApp(t, "/onboarding")
	if l := newButtons(tt); len(l) != 0 {
		t.Errorf("the welcome has a New button: %v", l)
	}
	// The project of the page shown.
	w := a.Workspace()
	for _, p := range w.Projects {
		if p.Name != "Research" {
			continue
		}
		a, tt := newMenuApp(t, "/board?project="+p.ID)
		tt.Key(ui.Cmd, ui.KeyN)
		settle(tt)
		if _, ok := panelOf(tt); !ok || a.Router.Path() != "/board" {
			t.Fatalf("⌘N opened nothing")
		}
		if !inPanel(tt, "Research") {
			t.Error("the panel is not in the board's project")
		}
	}
}

// No code routes to the start page any more: no "/new" link, no page
// registered for it.
func TestNoNewRoute(t *testing.T) {
	if _, ok := nui.Lookup("new"); ok {
		t.Fatal("a page is registered for /new")
	}
	re := regexp.MustCompile(`"/new(\?|")`)
	for _, root := range []string{".", ".."} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if root == ".." && (path == "../nui" || strings.HasPrefix(d.Name(), ".")) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if root == ".." && filepath.Dir(path) != ".." {
				return nil // the app's own files; nui is walked from "."
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if loc := re.FindIndex(b); loc != nil {
				t.Errorf("%s routes to /new: %q", path, b[loc[0]:loc[1]])
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// hasValue tells whether a field shows text v.
func hasValue(tt *ui.Tester, v string) bool {
	for _, x := range tt.AccessAll() {
		if x.Value == v {
			return true
		}
	}
	return false
}
