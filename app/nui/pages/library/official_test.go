package library

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	page "paddock/app/nui/pages/browser"
	"paddock/internal/browser"
)

// officialApp opens start on the sample with a browser under a temporary
// home (never the person's) that find finds or not.
func officialApp(t *testing.T, start string, find func() (browser.Install, error)) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	t.Setenv("PADDOCK_HOME", t.TempDir())
	home := t.TempDir()
	b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	page.SetLocalBrowser(a, func() *browser.Browser {
		x := browser.New(home)
		x.Settings.Port, x.Find = 1, find
		return x
	})
	tt := ui.NewTester(a.View, 1440, 1000)
	for range 3 {
		tt.Frame()
	}
	return a, tt
}

func noBrowser() (browser.Install, error) { return browser.Install{}, browser.ErrNotInstalled }

// Official extensions is a tab of Extensions with the browser's card: what
// it is, how it is doing, Open; the card opens the Browser page inside
// Extensions, and the way back returns to the tab.
func TestOfficialExtensions(t *testing.T) {
	a, tt := officialApp(t, "/library", noBrowser)
	for _, s := range []string{"Skills", "MCP", "Official extensions", "Installed"} {
		if !tt.HasText(s) {
			t.Errorf("no tab %q in %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Official extensions"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	has(t, tt, "Browser", "A Chrome your agents use; sign in once and they reuse it", "Not installed")
	if tt.HasText("Search skills and MCP servers") {
		t.Error("the catalog's search shows on Official extensions")
	}
	if err := tt.Click("Open: Browser"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if p := a.Router.Path(); p != "/library/browser" {
		t.Fatalf("the card went to %s", p)
	}
	has(t, tt, "No browser found", "Let agents use this browser", "Details")
	if tt.HasText("Official extensions") {
		t.Error("the tabs show over the browser's page")
	}
	if err := tt.Click("Back to Extensions"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if p := a.Router.Path(); p != "/library" || !tt.HasText("Official extensions") || !tt.HasText("Not installed") {
		t.Fatalf("back at %s: %q", p, tt.Texts())
	}
}

// /browser is still the browser's page, the same as inside Extensions.
func TestBrowserAlias(t *testing.T) {
	_, tt := officialApp(t, "/browser", noBrowser)
	has(t, tt, "Browser", "No browser found", "Let agents use this browser", "Details")
}
