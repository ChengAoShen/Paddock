package browser_test

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	_ "paddock/app/nui/pages/all"
	page "paddock/app/nui/pages/library/browser"
	"paddock/internal/browser"
)

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// local points the page at a browser under a temporary home on a free
// port (never the person's).
func local(t *testing.T, find func() (browser.Install, error), args ...string) *browser.Browser {
	home, err := os.MkdirTemp("", "paddock-browser-")
	if err != nil {
		t.Fatal(err)
	}
	// The browser may write its profile a moment after it quits.
	t.Cleanup(func() {
		for i := 0; i < 20 && os.RemoveAll(home) != nil; i++ {
			time.Sleep(250 * time.Millisecond)
		}
	})
	b := browser.New(home)
	b.Settings.Port = freePort(t)
	b.Find, b.Args = find, args

	return b
}

func useLocalBrowser(a *nui.App, b *browser.Browser) {
	page.SetLocalBrowser(a, func() *browser.Browser {
		c := browser.New(b.Home)
		c.Settings.Port, c.Find, c.Args = b.Settings.Port, b.Find, b.Args
		return c
	})
}

func newTester(t *testing.T, b *browser.Browser, lang string, dark bool) (*nui.App, *ui.Tester) {
	client.SetLanguage("en", true)
	nui.SetLang(lang)
	t.Cleanup(func() { nui.SetLang("en") })
	sb := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { sb.Close() })
	a := nui.New(sb, nui.Options{Start: "/library/browser", Sync: true})
	t.Cleanup(a.Close)
	useLocalBrowser(a, b)
	a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{Dark: dark})
	tt.SetScale(2)
	return a, tt
}

func shot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		return
	}
	nuitest.SavePNG(t, filepath.Join(dir, name+".png"), tt.Image())
}

func TestNoBrowserInstalled(t *testing.T) {
	b := local(t, func() (browser.Install, error) { return browser.Install{}, browser.ErrNotInstalled })
	_, tt := newTester(t, b, "en", false)
	for range 3 {
		tt.Frame()
	}
	if tt.HasText("Profile") {
		t.Error("the profile shows before Details is opened")
	}
	if err := tt.Click("Details"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, s := range []string{"Browser", "No browser found", "Let agents use this browser", "Profile", "Install", "1. Turn on Developer mode"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if tt.HasText("Open browser") {
		t.Error("Open browser without a browser")
	}
	shot(t, tt, "browser-missing")
}

// The page with a real browser: headless, a temporary profile, a page of
// its own. It skips when no browser is installed.
func TestTabs(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	if _, err := browser.Find(); err != nil {
		t.Skip(err)
	}
	if os.Getenv("GITHUB_ACTIONS") != "" {
		// The runners' Chrome lists a data: page's tab without its title
		// at times; the tab list is covered by internal/browser's tests.
		t.Skip("real browser page on GitHub runners")
	}
	b := local(t, browser.Find, "--headless=new", "--window-size=1200,800")
	ctx := context.Background()
	if err := b.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Quit(context.Background()) })
	html := "data:text/html," + url.PathEscape(`<title>Paddock test page</title><body style="background:#3b7;font:40px sans-serif">Hello from a test</body>`)
	req, _ := http.NewRequest("PUT", b.Endpoint()+"/json/new?"+html, nil)
	if res, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	} else {
		res.Body.Close()
	}
	time.Sleep(500 * time.Millisecond)
	for _, v := range []struct {
		lang string
		dark bool
	}{{"en", false}, {"zh", true}} {
		_, tt := newTester(t, b, v.lang, v.dark)
		// The page polls the browser's tabs: wait for the test page's
		// (slow CI machines take a few seconds to load it).
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
			tt.Frame()
			if tt.HasText("Paddock test page") {
				break
			}
		}
		tt.Frame()
		if v.lang == "en" {
			for _, s := range []string{"Running", "Bring to front", "Paddock test page"} {
				if !tt.HasText(s) {
					t.Errorf("no %q in %q", s, tt.Texts())
				}
			}
			if err := tt.Click("Paddock test page"); err != nil {
				t.Error(err)
			}
		}
		shot(t, tt, "browser-tabs-"+v.lang)
	}
}

// A copy of the extension from the Chrome Web Store pairs with a code:
// Pair turns the everyday-Chrome mode on and shows a one-time code (the
// bridge's port and eight letters) to enter in the extension's popup.
func TestPairShowsACode(t *testing.T) {
	b := local(t, func() (browser.Install, error) { return browser.Install{}, browser.ErrNotInstalled })
	_, tt := newTester(t, b, "en", false)
	for range 3 {
		tt.Frame()
	}
	if err := tt.Click("Pair"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	for range 3 {
		tt.Frame()
	}
	code := ""
	for _, s := range tt.Texts() {
		if len(s) == 15 && s[5] == '-' && s[10] == '-' || len(s) == 14 && s[4] == '-' && s[9] == '-' {
			code = s
		}
	}
	if code == "" || !tt.HasText("enter this code") {
		t.Fatalf("no code shown: %q", tt.Texts())
	}
	shot(t, tt, "browser-pair")
	c := browser.New(b.Home)
	if c.Settings.EffectiveMode() != "extension" {
		t.Errorf("mode %q after Pair", c.Settings.EffectiveMode())
	}
}

// An extension that connected before and sleeps now is paired, not lost:
// the card says it connects when needed, offers no Install, and the
// Extensions page has nothing to install.
func TestExtensionPairedAsleep(t *testing.T) {
	b := local(t, func() (browser.Install, error) {
		return browser.Install{Name: "Google Chrome", Path: "/nowhere"}, nil
	})
	if err := b.SaveSettings(browser.Settings{Mode: browser.ModeExtension, Port: b.Settings.Port}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.Dir(), "extension-seen"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, tt := newTester(t, b, "en", false)
	for range 3 {
		tt.Frame()
	}
	for _, s := range []string{"Paired · connects when needed", "Paired with Chrome", "Pair"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if tt.HasText("Install") {
		t.Error("Install offered for a paired extension")
	}
	shot(t, tt, "browser-ext-paired")
}
