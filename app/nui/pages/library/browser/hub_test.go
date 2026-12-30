package browser_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/browser"
)

// hubSource is the sample workspace as a remote Hub's, with a browser on
// the Hub's machine: one tab, 1000 by 500, whose viewer records what it
// is sent.
type hubSource struct {
	*sample.Mock
	perm string

	mu     sync.Mutex
	st     client.BrowserStatus
	err    error
	opened int
	frames int
	inputs []client.BrowserInput
}

func newHubSource(perm string) *hubSource {
	return &hubSource{Mock: sample.New(false), perm: perm, st: client.BrowserStatus{Machine: "studio.local", Browser: "Google Chrome", Running: true, Agents: true,
		Profile: "/home/hub/.paddock/browser/profile", Tabs: []client.BrowserTab{{ID: "T1", Title: "Sign in to Example", URL: "https://example.com/login"}}}}
}

func (s *hubSource) Kind() string { return "hub" }

func (s *hubSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w != nil {
		s.mu.Lock()
		w.Source, w.Hub.Perm = "hub", s.perm
		s.mu.Unlock()
	}
	return w, err
}

func (s *hubSource) BrowserStatus(ctx context.Context) (*client.BrowserStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	return &st, s.err
}

func (s *hubSource) OpenBrowser(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opened++
	s.st.Running = true
	return nil
}

func (s *hubSource) SetBrowserAgents(ctx context.Context, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Agents = on
	return nil
}

func picture(w, h int, shade uint8) []byte {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = shade
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, nil)
	return buf.Bytes()
}

func (s *hubSource) BrowserShot(ctx context.Context, tab string) ([]byte, error) {
	return picture(48, 24, 90), nil
}

func (s *hubSource) BrowserFrame(ctx context.Context, tab, have string) (*client.BrowserFrame, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frames++
	f := &client.BrowserFrame{Width: 1000, Height: 500, Tag: "f1"}
	if have != f.Tag {
		f.JPEG = picture(100, 50, 180)
	}
	return f, nil
}

func (s *hubSource) BrowserInput(ctx context.Context, tab string, events []client.BrowserInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inputs = append(s.inputs, events...)
	return nil
}

func (s *hubSource) sent() []client.BrowserInput {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]client.BrowserInput(nil), s.inputs...)
}

func (s *hubSource) asked() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frames
}

func hubTester(t *testing.T, src client.Source, phone bool, localBrowser ...*browser.Browser) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, src, "en", "/library/browser", nui.Platform{ShellVersion: "test", Phone: phone})
	if len(localBrowser) != 0 {
		useLocalBrowser(a, localBrowser[0])
	}
	if phone {
		return a, nuitest.Window(t, a.PhoneView("/library/browser"), 402, 874)
	}
	return a, nuitest.Window(t, a.View, 1440, 900)
}

func waitText(t *testing.T, tt *ui.Tester, want string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		tt.Advance(200 * time.Millisecond)
		if tt.HasText(want) {
			return
		}
	}
	t.Fatalf("no %q in %q", want, tt.Texts())
}

func waitFor(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		tt.Advance(200 * time.Millisecond)
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s: %q", what, tt.Texts())
}

// Paired with a remote Hub, the page is about the Hub machine's browser
// and says so; this computer's browser is not touched.
func TestHubBrowserPage(t *testing.T) {
	// This computer's browser must not be asked for anything.
	local(t, func() (browser.Install, error) {
		t.Error("the page looked for this computer's browser")
		return browser.Install{}, browser.ErrNotInstalled
	})
	src := newHubSource("full")
	_, tt := hubTester(t, src, false)
	waitText(t, tt, "Sign in to Example")
	if err := tt.Click("Details"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, s := range []string{"The agents' browser on Studio Mac. Sign in once and they reuse it.", "Google Chrome", "Running",
		"~/.paddock/browser/profile", "Its own profile on Studio Mac. Logins stay there.",
		"Click a tab to see and use it from here", "https://example.com/login"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	for _, s := range []string{"Bring to front", "Open browser", "Click a tab to show it in the browser"} {
		if tt.HasText(s) {
			t.Errorf("%q shows for another computer's browser", s)
		}
	}
	// What the agents' row gives and needs is its tooltip, not a grey line
	// under it (SPEC §11.3).
	line := "New conversations on Studio Mac get browser tools. Needs Node.js there."
	if tt.HasText(line) || !hasTip(tt, line) {
		t.Errorf("%q should be the row's tooltip only", line)
	}
	shot(t, tt, "browser-hub")

	// Closed: it can be started there.
	src.mu.Lock()
	src.st.Running, src.st.Tabs = false, nil
	src.mu.Unlock()
	waitText(t, tt, "Open browser")
	if err := tt.Click("Open browser"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the browser to be opened on the hub", func() bool {
		src.mu.Lock()
		defer src.mu.Unlock()
		return src.opened == 1
	})
}

// extHub is a Hub with the Chrome extension.
type extHub struct{ *hubSource }

func (s extHub) SetBrowserMode(context.Context, string) error { return nil }

func (s extHub) InstallBrowserExtension(context.Context) (*client.BrowserStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opened++
	st := s.st
	return &st, nil
}

// Chrome runs an older copy of the extension: Update opens Chrome's
// extensions page, and the line says which button to press there. It goes
// with the new copy.
func TestExtensionUpdate(t *testing.T) {
	src := extHub{newHubSource("full")}
	src.st.Mode, src.st.ExtensionPaired, src.st.ExtensionConnected, src.st.ExtensionOutdated = "extension", true, true, true
	a, tt := hubTester(t, src, false)
	const line = "Update opens chrome://extensions. Press ↻ on Paddock's card there."
	waitText(t, tt, line)
	if !tt.HasText("Update available") || tt.HasText("Install") {
		t.Errorf("%q", tt.Texts())
	}
	shot(t, tt, "browser-ext-update")
	nuitest.Click(t, tt, "Update the Chrome extension")
	waitFor(t, tt, "the extensions page", func() bool {
		src.mu.Lock()
		defer src.mu.Unlock()
		return src.opened == 1
	})
	src.mu.Lock()
	src.st.ExtensionOutdated = false
	src.mu.Unlock()
	a.Reload("browser:status")
	waitFor(t, tt, "the line to go", func() bool { return !tt.HasText(line) && !tt.HasText("Update available") })
}

// A Hub without a screen, and one without a browser, say so.
func TestHubBrowserNoDisplayOrNoBrowser(t *testing.T) {
	src := newHubSource("full")
	src.st.NoDisplay = true
	_, tt := hubTester(t, src, false)
	waitText(t, tt, "Studio Mac has no screen. Open a tab below to see it here.")

	src = newHubSource("full")
	src.st = client.BrowserStatus{Machine: "studio.local", Missing: true, Agents: true, Profile: "/home/hub/.paddock/browser/profile"}
	_, tt = hubTester(t, src, false)
	waitText(t, tt, "Studio Mac has no Chrome, Edge, Chromium or Brave. Install one there.")
	for _, s := range []string{"No browser found", "Let agents use this browser"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	for _, s := range []string{"Open browser", "Open tabs", "No open tabs", "The browser is closed"} {
		if tt.HasText(s) {
			t.Errorf("%q shows with no browser on the hub", s)
		}
	}
}

// A Hub from before it shared its browser: the page is today's, about
// this computer's browser, and says why.
func TestHubBrowserOlderHub(t *testing.T) {
	b := local(t, func() (browser.Install, error) { return browser.Install{}, browser.ErrNotInstalled })
	src := newHubSource("full")
	src.err = client.ErrOldHub
	_, tt := hubTester(t, src, false, b)
	waitText(t, tt, "Studio Mac runs an older Paddock. Below is this machine's browser, which the Hub's agents don't use.")
	if !tt.HasText("No browser found") || !hasTip(tt, "New conversations on this machine get browser tools. Needs Node.js.") {
		t.Errorf("not this computer's browser: %q", tt.Texts())
	}
}

// The viewer: the tab's picture at its size, and clicks, the wheel, text
// and keys sent to the tab in the tab's coordinates; it stops asking for
// pictures when closed.
func TestHubBrowserViewer(t *testing.T) {
	src := newHubSource("full")
	_, tt := hubTester(t, src, false)
	waitText(t, tt, "Sign in to Example")
	if err := tt.Click("Sign in to Example"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "All tabs")
	var pic ui.Rect
	waitFor(t, tt, "the tab's picture", func() bool {
		r, ok := tt.Find("The tab, shown from Studio Mac")
		pic = r
		return ok && r.W > 0
	})
	if !tt.HasText("A tab on Studio Mac. Click and type here as in the page.") {
		t.Errorf("the viewer does not say whose tab it is: %q", tt.Texts())
	}
	// 1000 by 500 CSS pixels, shown at that size or the page's width.
	if pic.W > 1000.5 || pic.W < 300 || pic.H < pic.W/2-1 || pic.H > pic.W/2+1 {
		t.Fatalf("the picture is %vx%v", pic.W, pic.H)
	}
	scale := 1000 / float64(pic.W)

	// A click a quarter in and half down lands at 250, 250 of the tab.
	tt.ClickAt(ui.Point{X: pic.X + pic.W/4, Y: pic.Y + pic.H/2})
	waitFor(t, tt, "the click", func() bool { return len(src.sent()) == 1 })
	c := src.sent()[0]
	if c.Type != "click" || c.Button != "left" || c.Clicks != 1 || c.X < 248 || c.X > 252 || c.Y < 248 || c.Y > 252 {
		t.Fatalf("click %+v (scale %v)", c, scale)
	}
	// Typing, and keys by name: they go to the page, not to this window.
	tt.Type("hunter2")
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Wheel(ui.Point{X: pic.X + pic.W/2, Y: pic.Y + pic.H/2}, 0, 30, false, 0)
	waitFor(t, tt, "the keys and the wheel", func() bool { return len(src.sent()) >= 6 })
	got := src.sent()[1:]
	if got[0].Type != "text" || got[0].Text != "hunter2" {
		t.Errorf("typed %+v", got[0])
	}
	if got[1].Type != "key" || got[1].Key != "Enter" || got[1].Shift {
		t.Errorf("enter %+v", got[1])
	}
	if got[2].Type != "key" || got[2].Key != "Tab" || !got[2].Shift {
		t.Errorf("shift-tab %+v", got[2])
	}
	if got[3].Type != "key" || got[3].Key != "a" || !got[3].Ctrl {
		t.Errorf("ctrl-a %+v", got[3])
	}
	if w := got[4]; w.Type != "wheel" || w.DY <= 0 || w.X < 495 || w.X > 505 {
		t.Errorf("wheel %+v", w)
	}
	// The buttons for keys the window keeps.
	n := len(src.sent())
	if err := tt.Click("Esc"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "Esc", func() bool { return len(src.sent()) == n+1 })
	if e := src.sent()[n]; e.Type != "key" || e.Key != "Escape" {
		t.Errorf("esc %+v", e)
	}

	// Pictures keep being asked for while it shows, and stop when closed.
	a := src.asked()
	waitFor(t, tt, "more pictures", func() bool { return src.asked() >= a+2 })
	if err := tt.Click("All tabs"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "Open tabs")
	tt.Advance(500 * time.Millisecond)
	a = src.asked()
	for range 20 {
		tt.Advance(400 * time.Millisecond)
	}
	if src.asked() != a {
		t.Fatalf("%d pictures asked for after the viewer closed", src.asked()-a)
	}
	if len(src.sent()) != n+1 {
		t.Errorf("input sent after the viewer closed: %+v", src.sent()[n+1:])
	}
}

// The viewer ends when this device's permission drops below full while
// it shows: no more pictures are asked for.
func TestHubBrowserViewerPermissionDrops(t *testing.T) {
	src := newHubSource("full")
	a, tt := hubTester(t, src, false)
	waitText(t, tt, "Sign in to Example")
	if err := tt.Click("Sign in to Example"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "All tabs")
	n := src.asked()
	waitFor(t, tt, "pictures", func() bool { return src.asked() >= n+2 })
	src.mu.Lock()
	src.perm = "view"
	src.mu.Unlock()
	a.Refresh()
	waitFor(t, tt, "the viewer to close", func() bool { return !tt.HasText("All tabs") })
	tt.Advance(500 * time.Millisecond)
	n = src.asked()
	for range 10 {
		tt.Advance(400 * time.Millisecond)
	}
	if src.asked() != n {
		t.Fatalf("%d pictures asked for after the permission dropped", src.asked()-n)
	}
}

// A device with less than full permission sees the tabs and cannot open
// the viewer or change anything; a phone has no viewer either.
func TestHubBrowserViewOnly(t *testing.T) {
	src := newHubSource("view")
	_, tt := hubTester(t, src, false)
	waitText(t, tt, "Sign in to Example")
	if tt.HasText("Click a tab to see and use it from here") {
		t.Error("a view-only device is offered the viewer")
	}
	_ = tt.Click("Sign in to Example")
	for range 5 {
		tt.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	if tt.HasText("All tabs") || src.asked() != 0 {
		t.Fatalf("a view-only device opened the viewer: %d pictures, %q", src.asked(), tt.Texts())
	}

	src = newHubSource("full")
	_, pt := hubTester(t, src, true)
	waitText(t, pt, "Sign in to Example")
	_ = pt.Click("Sign in to Example")
	for range 5 {
		pt.Frame()
		time.Sleep(20 * time.Millisecond)
	}
	if pt.HasText("All tabs") || src.asked() != 0 {
		t.Fatalf("a phone opened the viewer: %q", pt.Texts())
	}
}

// TestHubViewerRealBrowser is the whole way in one process: the page, the
// client of a remote Hub, the Hub's browser API and a real browser
// (headless, a temporary profile). A field is clicked and typed into
// through the viewer. It skips when no browser is installed.
func TestHubViewerRealBrowser(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	if _, err := browser.Find(); err != nil {
		t.Skip(err)
	}
	b := local(t, browser.Find, "--headless=new", "--window-size=900,600")
	if err := b.SaveSettings(b.Settings); err != nil { // the port, for the API's own Browser
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := b.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Quit(context.Background()) })
	page := `<title>Hub sign-in</title><body style="margin:0;background:navy"><form onsubmit="document.title='sent:'+q.value;return false">
		<input id="q" style="position:absolute;left:0;top:0;width:100%;height:50%;font-size:40px;box-sizing:border-box;border:0;background:white"></form></body>`
	req, _ := http.NewRequest("PUT", b.Endpoint()+"/json/new?data:text/html,"+url.PathEscape(page), nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var made browser.Tab
	_ = json.NewDecoder(res.Body).Decode(&made)
	res.Body.Close()

	// The "Hub": agentd's routes of the browser, and nothing else.
	api := &browser.API{Browser: func() *browser.Browser {
		c := browser.New(b.Home)
		c.Find, c.Args = b.Find, b.Args
		return c
	}, Every: 30 * time.Millisecond}
	mux := http.NewServeMux()
	api.Routes(mux)
	hub := httptest.NewServer(mux)
	defer hub.Close()
	defer api.Close()
	src := client.NewHub(client.HubOptions{Name: "lab-server", Transport: http.DefaultTransport, Gateway: hub.URL, Agentd: hub.URL})
	defer src.Close()

	_, tt := hubTester(t, src, false)
	waitText(t, tt, "The agents' browser on lab-server. Sign in once and they reuse it.")
	// The tab shows under the page's address until it has loaded.
	waitFor(t, tt, "the tab's card", func() bool { return tt.Click("Hub sign-in") == nil })
	var pic ui.Rect
	waitFor(t, tt, "the tab's picture", func() bool {
		r, ok := tt.Find("The tab, shown from lab-server")
		pic = r
		return ok && r.W > 0
	})
	// What came is a picture of the page: the white field over the navy
	// body.
	shot(t, tt, "browser-hub-viewer")
	gray := func(fx, fy float32) uint8 {
		return color.GrayModel.Convert(tt.Image().At(int(pic.X+pic.W*fx), int(pic.Y+pic.H*fy))).(color.Gray).Y
	}
	if top, bottom := gray(0.5, 0.25), gray(0.5, 0.75); top < 200 || bottom > 80 {
		t.Errorf("the picture is not the page: gray %d over %d", top, bottom)
	}
	title := func() string {
		tabs, _ := b.Tabs(ctx)
		for _, x := range tabs {
			if x.ID == made.ID {
				return x.Title
			}
		}
		return ""
	}
	tt.ClickAt(ui.Point{X: pic.X + pic.W/2, Y: pic.Y + pic.H/4})
	tt.Type("opensesame")
	tt.Key(0, ui.KeyEnter)
	waitFor(t, tt, "the page to take the typing", func() bool { return title() == "sent:opensesame" })
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "opensesame") {
		t.Error("what was typed is kept in this window")
	}
}

// hasTip reports whether an element's tooltip is tip.
func hasTip(tt *ui.Tester, tip string) bool {
	for _, x := range tt.AccessAll() {
		if x.Description == tip {
			return true
		}
	}
	return false
}
