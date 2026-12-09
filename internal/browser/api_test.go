package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeChrome stands in for a browser's DevTools endpoint: one tab, whose
// connection records the commands it is sent and answers a picture.
type fakeChrome struct {
	srv *httptest.Server

	mu       sync.Mutex
	cmds     []string // "Method {params}"
	conns    int      // connections to the tab open now
	activate []string
	color    uint8 // the picture's shade: change it to change the picture
}

func newFakeChrome(t *testing.T) (*fakeChrome, *Browser) {
	t.Helper()
	f := &fakeChrome{}
	mux := http.NewServeMux()
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	host := strings.TrimPrefix(f.srv.URL, "http://")
	mux.HandleFunc("/json/version", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"Browser":"Chrome/999.0","webSocketDebuggerUrl":"ws://%s/devtools/browser/x"}`, host)
	})
	mux.HandleFunc("/json/list", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[{"id":"T1","type":"page","title":"Sign in","url":"https://example.com/login","webSocketDebuggerUrl":"ws://%s/devtools/page/T1"},
			{"id":"W1","type":"service_worker","title":"sw","url":"https://example.com/sw.js"}]`, host)
	})
	mux.HandleFunc("/json/activate/", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.activate = append(f.activate, strings.TrimPrefix(r.URL.Path, "/json/activate/"))
		f.mu.Unlock()
		io.WriteString(w, "Target activated")
	})
	mux.HandleFunc("/devtools/page/T1", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		f.mu.Lock()
		f.conns++
		f.mu.Unlock()
		defer func() {
			f.mu.Lock()
			f.conns--
			f.mu.Unlock()
		}()
		for {
			_, data, err := c.Read(r.Context())
			if err != nil {
				return
			}
			var req struct {
				ID     int             `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			_ = json.Unmarshal(data, &req)
			f.mu.Lock()
			f.cmds = append(f.cmds, req.Method+" "+string(req.Params))
			shade := f.color
			f.mu.Unlock()
			result := `{}`
			switch req.Method {
			case "Page.getLayoutMetrics":
				result = `{"cssVisualViewport":{"pageX":0,"pageY":0,"clientWidth":1280,"clientHeight":800}}`
			case "Page.captureScreenshot":
				img := image.NewGray(image.Rect(0, 0, 64, 40))
				for i := range img.Pix {
					img.Pix[i] = shade
				}
				var buf bytes.Buffer
				_ = jpeg.Encode(&buf, img, nil)
				result = `{"data":"` + base64.StdEncoding.EncodeToString(buf.Bytes()) + `"}`
			}
			// An event first, as a real browser sends them in between.
			_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"method":"Page.frameNavigated","params":{}}`))
			_ = c.Write(r.Context(), websocket.MessageText, []byte(fmt.Sprintf(`{"id":%d,"result":%s}`, req.ID, result)))
		}
	})
	b := New(t.TempDir())
	_, port, _ := net.SplitHostPort(host)
	b.Settings.Port, _ = strconv.Atoi(port)
	b.Find = func() (Install, error) { return Install{Name: "Fake Chrome", Path: "/nowhere"}, nil }
	if err := b.SaveSettings(b.Settings); err != nil {
		t.Fatal(err)
	}
	return f, b
}

func (f *fakeChrome) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.cmds...)
}

func (f *fakeChrome) open() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.conns
}

// apiServer serves a's routes and calls them.
func apiServer(t *testing.T, a *API) func(method, path, body string) (*http.Response, []byte) {
	t.Helper()
	mux := http.NewServeMux()
	a.Routes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Cleanup(a.Close)
	return func(method, path, body string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, b
	}
}

func TestAPIStatusAndSettings(t *testing.T) {
	f, b := newFakeChrome(t)
	oldND := NoDisplay
	NoDisplay = func() bool { return true }
	defer func() { NoDisplay = oldND }()
	a := &API{Browser: func() *Browser {
		c := New(b.Home)
		c.Find = b.Find
		return c
	}, Machine: func() string { return "studio" }}
	call := apiServer(t, a)

	var st Status
	res, body := call("GET", "/v1/browser", "")
	if err := json.Unmarshal(body, &st); err != nil || res.StatusCode != 200 {
		t.Fatalf("status: %s %s", res.Status, body)
	}
	if st.Machine != "studio" || st.Browser != "Fake Chrome" || st.Missing || !st.NoDisplay || !st.Running || st.Version != "Chrome/999.0" || !st.Agents ||
		!strings.HasSuffix(st.Profile, "profile") || len(st.Tabs) != 1 || st.Tabs[0] != (TabInfo{ID: "T1", Title: "Sign in", URL: "https://example.com/login"}) {
		t.Fatalf("status %+v", st)
	}
	// Nothing of the DevTools endpoint leaks: a tab is its id, title and
	// address.
	if strings.Contains(string(body), "webSocket") || strings.Contains(string(body), "devtools") {
		t.Fatalf("the status carries the DevTools address: %s", body)
	}

	res, body = call("PUT", "/v1/browser/settings", `{"agents":false}`)
	st = Status{}
	if json.Unmarshal(body, &st); res.StatusCode != 200 || st.Agents {
		t.Fatalf("agents off: %s %s", res.Status, body)
	}
	if New(b.Home).Settings.AgentsOn() {
		t.Fatal("the setting was not saved")
	}
	if got := New(b.Home).Port(); got != b.Port() {
		t.Fatalf("saving the setting lost the port: %d", got)
	}
	call("PUT", "/v1/browser/settings", `{"agents":true}`)
	if !New(b.Home).Settings.AgentsOn() {
		t.Fatal("agents not back on")
	}

	// A small picture; bringing a tab to the front; tabs that are not there.
	res, body = call("GET", "/v1/browser/tabs/T1/shot?width=320", "")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" || len(body) < 4 || body[0] != 0xFF || body[1] != 0xD8 {
		t.Fatalf("shot: %s %q", res.Status, res.Header.Get("Content-Type"))
	}
	if res, body = call("POST", "/v1/browser/tabs/T1/activate", ""); res.StatusCode != 200 {
		t.Fatalf("activate: %s %s", res.Status, body)
	}
	f.mu.Lock()
	if len(f.activate) != 1 || f.activate[0] != "T1" {
		t.Errorf("activated %v", f.activate)
	}
	f.mu.Unlock()
	for _, p := range []string{"/v1/browser/tabs/nope/shot", "/v1/browser/tabs/W1/frame", "/v1/browser/tabs/..%2Fversion/shot"} {
		if res, body = call("GET", p, ""); res.StatusCode != 404 || !strings.Contains(string(body), "no tab") {
			t.Errorf("%s: %s %s", p, res.Status, body)
		}
	}
	if res, _ = call("POST", "/v1/browser/tabs/nope/input", `{"events":[{"type":"click","x":1,"y":1}]}`); res.StatusCode != 404 {
		t.Errorf("input to a missing tab: %s", res.Status)
	}
}

// No browser installed, or one that does not run: the status says so
// rather than nothing.
func TestAPIStatusWithoutBrowser(t *testing.T) {
	home := t.TempDir()
	port := freePort(t)
	a := &API{Browser: func() *Browser {
		b := New(home)
		b.Settings.Port = port
		b.Find = notInstalled
		return b
	}}
	call := apiServer(t, a)
	var st Status
	res, body := call("GET", "/v1/browser", "")
	if json.Unmarshal(body, &st); res.StatusCode != 200 || !st.Missing || st.Browser != "" || st.Running || st.Tabs == nil || st.Machine == "" {
		t.Fatalf("status %s %+v", res.Status, st)
	}
	if res, body = call("POST", "/v1/browser/open", ""); res.StatusCode < 400 || !strings.Contains(string(body), "installed") {
		t.Fatalf("open without a browser: %s %s", res.Status, body)
	}
	if res, body = call("GET", "/v1/browser/tabs/T1/frame", ""); res.StatusCode < 400 {
		t.Fatalf("frame without a browser: %s %s", res.Status, body)
	}
}

// The viewer: pictures while it asks, the same picture not sent twice,
// input as DevTools commands, and the tab let go once it stops asking.
func TestAPIViewer(t *testing.T) {
	f, b := newFakeChrome(t)
	a := &API{Browser: func() *Browser { return New(b.Home) }, Idle: 300 * time.Millisecond, Every: 40 * time.Millisecond}
	call := apiServer(t, a)

	res, body := call("GET", "/v1/browser/tabs/T1/frame", "")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("frame: %s %s", res.Status, body)
	}
	img, err := jpeg.Decode(bytes.NewReader(body))
	if err != nil || img.Bounds().Dx() != 64 {
		t.Fatalf("frame is no picture: %v", err)
	}
	if res.Header.Get("X-Paddock-Width") != "1280" || res.Header.Get("X-Paddock-Height") != "800" {
		t.Fatalf("the tab's size: %v", res.Header)
	}
	tag := res.Header.Get("X-Paddock-Frame")
	if tag == "" {
		t.Fatal("no frame tag")
	}
	if a.Viewing() != 1 || f.open() != 1 {
		t.Fatalf("viewers %d, connections %d", a.Viewing(), f.open())
	}
	// The same picture again is not sent again.
	time.Sleep(60 * time.Millisecond)
	if res, body = call("GET", "/v1/browser/tabs/T1/frame?have="+tag, ""); res.StatusCode != http.StatusNotModified || len(body) != 0 {
		t.Fatalf("unchanged frame: %s, %d bytes", res.Status, len(body))
	}
	// Asked faster than Every, the browser is not asked again.
	before := len(f.commands())
	for range 5 {
		call("GET", "/v1/browser/tabs/T1/frame?have="+tag, "")
	}
	if n := len(f.commands()) - before; n > 2 {
		t.Errorf("5 quick frames took %d commands of the browser", n)
	}
	// A changed page is a new picture.
	f.mu.Lock()
	f.color = 200
	f.mu.Unlock()
	time.Sleep(60 * time.Millisecond)
	res, body = call("GET", "/v1/browser/tabs/T1/frame?have="+tag, "")
	if res.StatusCode != 200 || res.Header.Get("X-Paddock-Frame") == tag || len(body) == 0 {
		t.Fatalf("changed frame: %s tag %s", res.Status, res.Header.Get("X-Paddock-Frame"))
	}
	if img, err = jpeg.Decode(bytes.NewReader(body)); err != nil || color.GrayModel.Convert(img.At(5, 5)).(color.Gray).Y < 150 {
		t.Fatalf("the new picture is the old one: %v", err)
	}

	// Input: a click, the wheel, typing, a key, a shortcut.
	f.mu.Lock()
	f.cmds = nil
	f.mu.Unlock()
	events := `{"events":[
		{"type":"click","x":120.5,"y":48},
		{"type":"click","x":10,"y":20,"button":"right","shift":true},
		{"type":"click","x":10,"y":20,"clicks":2},
		{"type":"wheel","x":300,"y":400,"dy":120},
		{"type":"text","text":"hello wörld"},
		{"type":"key","key":"Enter"},
		{"type":"key","key":"Tab","shift":true},
		{"type":"key","key":"a","ctrl":true},
		{"type":"move","x":5,"y":6}]}`
	if res, body = call("POST", "/v1/browser/tabs/T1/input", events); res.StatusCode != 200 {
		t.Fatalf("input: %s %s", res.Status, body)
	}
	type cmd struct {
		method string
		p      map[string]any
	}
	var got []cmd
	for _, c := range f.commands() {
		m, raw, _ := strings.Cut(c, " ")
		var p map[string]any
		_ = json.Unmarshal([]byte(raw), &p)
		got = append(got, cmd{m, p})
	}
	want := []struct {
		method string
		has    map[string]any
	}{
		{"Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": 120.5, "y": 48.0}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mousePressed", "button": "left", "clickCount": 1.0, "x": 120.5}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mouseReleased", "button": "left", "clickCount": 1.0}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved"}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mousePressed", "button": "right", "modifiers": 8.0}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mouseReleased", "button": "right"}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved"}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mousePressed", "clickCount": 1.0}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mouseReleased", "clickCount": 1.0}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mousePressed", "clickCount": 2.0}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mouseReleased", "clickCount": 2.0}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": 300.0, "y": 400.0, "deltaY": 120.0, "deltaX": 0.0}},
		{"Input.insertText", map[string]any{"text": "hello wörld"}},
		{"Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "Enter", "text": "\r", "windowsVirtualKeyCode": 13.0}},
		{"Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "Enter"}},
		{"Input.dispatchKeyEvent", map[string]any{"type": "rawKeyDown", "key": "Tab", "modifiers": 8.0}},
		{"Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "Tab"}},
		{"Input.dispatchKeyEvent", map[string]any{"type": "rawKeyDown", "key": "a", "modifiers": 2.0, "windowsVirtualKeyCode": 65.0}},
		{"Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "a"}},
		{"Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": 5.0, "y": 6.0}},
	}
	if len(got) != len(want) {
		t.Fatalf("%d commands, want %d: %v", len(got), len(want), f.commands())
	}
	for i, w := range want {
		if got[i].method != w.method {
			t.Errorf("command %d is %s, want %s", i, got[i].method, w.method)
			continue
		}
		for k, v := range w.has {
			if got[i].p[k] != v {
				t.Errorf("command %d (%s): %s is %v, want %v", i, w.method, k, got[i].p[k], v)
			}
		}
	}
	if _, typed := got[15].p["text"]; typed {
		t.Error("Shift+Tab types text")
	}

	// What is no viewer's input is refused whole: nothing reaches the tab,
	// and no other DevTools command can be asked for.
	f.mu.Lock()
	f.cmds = nil
	f.mu.Unlock()
	for _, bad := range []string{
		`{"events":[{"type":"click","x":1,"y":1},{"type":"Runtime.evaluate","text":"document.cookie"}]}`,
		`{"events":[{"type":"key","key":"NoSuchKey"}]}`,
		`{"events":[{"type":"click","x":-5,"y":1}]}`,
		`{"events":[{"type":"click","x":1,"y":1,"button":"back"}]}`,
		`{"events":[{"type":"text","text":"` + strings.Repeat("x", maxInputText+1) + `"}]}`,
		`{"events":[` + strings.TrimSuffix(strings.Repeat(`{"type":"move","x":1,"y":1},`, maxInputEvents+1), ",") + `]}`,
		`not json`,
	} {
		if res, body = call("POST", "/v1/browser/tabs/T1/input", bad); res.StatusCode != 400 {
			t.Errorf("bad input %.60s: %s %s", bad, res.Status, body)
		}
	}
	if cmds := f.commands(); len(cmds) != 0 {
		t.Errorf("refused input reached the tab: %v", cmds)
	}
	if a.Viewing() != 1 {
		t.Errorf("a refused input dropped the viewer")
	}

	// The viewer closed: nobody asks, and the tab is let go.
	deadline := time.Now().Add(5 * time.Second)
	for (a.Viewing() != 0 || f.open() != 0) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if a.Viewing() != 0 || f.open() != 0 {
		t.Fatalf("after the viewer closed: %d viewers, %d connections", a.Viewing(), f.open())
	}
	before = len(f.commands())
	time.Sleep(200 * time.Millisecond)
	if len(f.commands()) != before {
		t.Error("pictures are still taken with no viewer")
	}
}

// A machine without a screen starts the browser without a window.
func TestHeadlessWithoutDisplay(t *testing.T) {
	old := NoDisplay
	defer func() { NoDisplay = old }()
	b := New(t.TempDir())
	has := func(args []string) bool {
		for _, a := range args {
			if strings.HasPrefix(a, "--headless") {
				return true
			}
		}
		return false
	}
	NoDisplay = func() bool { return false }
	if has(b.launchArgs()) {
		t.Error("headless with a display")
	}
	NoDisplay = func() bool { return true }
	if !has(b.launchArgs()) {
		t.Error("a window without a display")
	}
	b.Args = []string{"--headless=old"}
	n := 0
	for _, a := range b.launchArgs() {
		if strings.HasPrefix(a, "--headless") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d headless flags", n)
	}
	// Chrome's disk cache in the profile is capped
	if !slices.Contains(b.launchArgs(), "--disk-cache-size=104857600") {
		t.Errorf("no disk cache cap: %v", b.launchArgs())
	}
}

// TestRealViewer uses a page of a real browser (headless, a temporary
// profile) through the API as the app's viewer does: it sees the page,
// clicks its field, types, and presses Enter. It skips when no browser is
// installed.
func TestRealViewer(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	if _, err := Find(); err != nil {
		t.Skip(err)
	}
	b := New(t.TempDir())
	b.Settings.Port = freePort(t)
	if err := b.SaveSettings(b.Settings); err != nil {
		t.Fatal(err)
	}
	b.Args = []string{"--headless=new", "--window-size=800,600"}
	ctx := context.Background()
	if err := b.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = b.Quit(context.Background())
		time.Sleep(500 * time.Millisecond) // its last writes to the profile
	})
	// A sign-in form of sorts: the field fills the top of the page, and
	// submitting puts what was typed in the title.
	page := `<title>form</title><body style="margin:0"><form onsubmit="document.title='sent:'+q.value;return false">
		<input id="q" style="position:absolute;left:0;top:0;width:400px;height:60px;font-size:30px" onfocus="document.title='focused'"></form>
		<div style="height:3000px"></div></body>`
	req, _ := http.NewRequest("PUT", b.Endpoint()+"/json/new?"+"data:text/html,"+url.PathEscape(page), nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var tab Tab
	_ = json.NewDecoder(res.Body).Decode(&tab)
	res.Body.Close()
	if tab.ID == "" {
		t.Fatal("no tab")
	}
	a := &API{Browser: func() *Browser { return New(b.Home) }, Every: 20 * time.Millisecond}
	call := apiServer(t, a)
	title := func() string {
		tabs, _ := b.Tabs(ctx)
		for _, x := range tabs {
			if x.ID == tab.ID {
				return x.Title
			}
		}
		return ""
	}
	waitTitle := func(want string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for title() != want && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if got := title(); got != want {
			t.Fatalf("the page's title is %q, want %q", got, want)
		}
	}
	waitTitle("form")

	r, body := call("GET", "/v1/browser/tabs/"+tab.ID+"/frame", "")
	if r.StatusCode != 200 {
		t.Fatalf("frame: %s %s", r.Status, body)
	}
	img, err := jpeg.Decode(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	w, _ := strconv.ParseFloat(r.Header.Get("X-Paddock-Width"), 64)
	h, _ := strconv.ParseFloat(r.Header.Get("X-Paddock-Height"), 64)
	if w < 300 || h < 200 || float64(img.Bounds().Dx()) < w*0.9 {
		t.Fatalf("the tab is %vx%v, its picture %v", w, h, img.Bounds())
	}
	input := func(events string) {
		t.Helper()
		if r, body := call("POST", "/v1/browser/tabs/"+tab.ID+"/input", `{"events":[`+events+`]}`); r.StatusCode != 200 {
			t.Fatalf("input %s: %s %s", events, r.Status, body)
		}
	}
	input(`{"type":"click","x":100,"y":30}`)
	waitTitle("focused")
	input(`{"type":"text","text":"paddock"},{"type":"key","key":"Backspace"},{"type":"text","text":"K 你好"}`)
	input(`{"type":"key","key":"Enter"}`)
	waitTitle("sent:paddocK 你好")
	// The wheel scrolls the page: its next picture differs.
	_, before := call("GET", "/v1/browser/tabs/"+tab.ID+"/frame", "")
	input(`{"type":"wheel","x":200,"y":300,"dy":400}`)
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, after := call("GET", "/v1/browser/tabs/"+tab.ID+"/frame", "")
		if !bytes.Equal(before, after) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the page did not scroll")
		}
		time.Sleep(100 * time.Millisecond)
	}
}
