package nui_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/newmenu"
	_ "paddock/app/nui/pages/all"
)

func newMenuApp(t *testing.T, start string) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, 1440, 1300)
	for range 3 {
		tt.Frame()
	}
	return a, tt
}

// Every way to start work opens the small "＋ New" menu over the page
// shown; none goes to a page of its own (the start page is gone).
func TestEntriesOpenNewMenu(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, a *nui.App, tt *ui.Tester)
	}{
		{"⌘N", func(t *testing.T, a *nui.App, tt *ui.Tester) { tt.Key(ui.Cmd, ui.KeyN) }},
		{"sidebar ＋", func(t *testing.T, a *nui.App, tt *ui.Tester) {
			if err := tt.Click("Start agents in a project"); err != nil {
				t.Fatal(err)
			}
		}},
		{"palette", func(t *testing.T, a *nui.App, tt *ui.Tester) {
			tt.Key(ui.Cmd, ui.KeyK)
			tt.Frame()
			tt.Type("New task")
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
		}},
		{"project menu", func(t *testing.T, a *nui.App, tt *ui.Tester) {
			if err := tt.RightClick("Research"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.ChooseMenuItem("Start agents in this project"); err != nil {
				t.Fatalf("%v: %q", err, tt.Menu())
			}
		}},
		{"add an agent", func(t *testing.T, a *nui.App, tt *ui.Tester) { nui.AddAgentUnder(a, "a-backend") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newMenuApp(t, "/settings")
			if newmenu.IsOpen(a) {
				t.Fatal("open before")
			}
			tc.do(t, a, tt)
			for range 3 {
				tt.Frame()
			}
			if p := a.Router.Path(); p != "/settings" {
				t.Fatalf("went to %q", p)
			}
			if !newmenu.IsOpen(a) {
				t.Fatalf("the menu did not open: %q", tt.Texts())
			}
			want := "New conversation"
			if tc.name == "add an agent" {
				want = "It works under Backend and reports to it"
			}
			if !tt.HasText(want) {
				t.Fatalf("no %q: %q", want, tt.Texts())
			}
		})
	}
}

// An old link to the start page (a deep link, a bookmark) opens the menu
// over the page it came from, with what it carried.
func TestLegacyNewLinkOpensMenu(t *testing.T) {
	a, tt := newMenuApp(t, "/settings")
	a.Go("/new?prompt=" + "fix%20the%20login")
	for range 4 {
		tt.Frame()
	}
	if p := a.Router.Path(); p != "/settings" {
		t.Fatalf("stayed on %q", p)
	}
	if !newmenu.IsOpen(a) || !tt.HasText("New conversation") || !hasValue(tt, "fix the login") {
		t.Fatalf("the menu did not open with the prompt: %q", tt.Texts())
	}

	b, bt := newMenuApp(t, "/new?parent=a-backend")
	for range 4 {
		bt.Frame()
	}
	if p := b.Router.Path(); p != "/home" {
		t.Fatalf("a first page /new stayed on %q", p)
	}
	if !newmenu.IsOpen(b) || !bt.HasText("It works under Backend and reports to it") {
		t.Fatalf("not under the agent: %q", bt.Texts())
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
