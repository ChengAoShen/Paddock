package browser

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The extension in a real Chromium, driven by the pinned Playwright MCP as
// two conversations: BROWSER_E2E=1 go test ./internal/browser -run TestExtensionE2E
// (Chromium from Playwright's cache; Chrome itself loads no extension by flag).

const (
	gaveUp    = "Paddock stopped waiting"
	stoppedBy = "stopped by the user"
)

type e2eAgent struct {
	t   *testing.T
	sid string
	in  io.Writer
	out chan string
	id  int
}

func (a *e2eAgent) rpc(method string, params any, limit time.Duration) string {
	a.t.Helper()
	a.id++
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": a.id, "method": method, "params": params})
	fmt.Fprintf(a.in, "%s\n", b)
	over := time.After(limit)
	for {
		select {
		case l := <-a.out:
			var r struct{ ID int }
			if json.Unmarshal([]byte(l), &r) == nil && r.ID == a.id {
				return l
			}
		case <-over:
			a.t.Fatalf("%s: no answer to %v in %v", a.sid, params, limit)
		}
	}
}

func (a *e2eAgent) call(tool string, args map[string]any, want string) string {
	a.t.Helper()
	at := time.Now()
	l := a.rpc("tools/call", map[string]any{"name": tool, "arguments": args}, 20*time.Second)
	a.t.Logf("%s %s: %.2fs", a.sid, tool, time.Since(at).Seconds())
	if !strings.Contains(l, want) || strings.Contains(l, `"isError":true`) != (want == gaveUp || want == stoppedBy) {
		a.t.Fatalf("%s %s %v: want %q in %.600s", a.sid, tool, args, want, l)
	}
	return l
}

func e2eTools(t *testing.T, home, sid string) *e2eAgent {
	b := New(home)
	b.session = sid
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan struct{})
	cmd := b.MCPCommandFor(sid)
	t.Chdir(t.TempDir())
	go func() { defer close(done); _ = b.ServeMCP(t.Context(), inR, outW, cmd) }()
	a := &e2eAgent{t: t, sid: sid, in: inW, out: make(chan string, 100)}
	go func() {
		r := bufio.NewReaderSize(outR, 1<<20)
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return
			}
			a.out <- l
		}
	}()
	t.Cleanup(func() { inW.Close(); <-done; outW.Close() })
	a.rpc("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "t", "version": "1"}}, 30*time.Second)
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	return a
}

func TestExtensionE2E(t *testing.T) {
	if os.Getenv("BROWSER_E2E") != "1" {
		t.Skip("set BROWSER_E2E=1")
	}
	cache := os.Getenv("PLAYWRIGHT_BROWSERS_PATH")
	if cache == "" {
		h, _ := os.UserHomeDir()
		cache = filepath.Join(h, "Library/Caches/ms-playwright")
	}
	found, _ := filepath.Glob(filepath.Join(cache, "chromium-*/*/*.app/Contents/MacOS/*"))
	if len(found) == 0 {
		t.Skip("no Chromium in " + cache)
	}
	home := t.TempDir()
	b := New(home)
	if err := b.SaveSettings(Settings{Mode: ModeExtension, Port: 23456}); err != nil {
		t.Fatal(err)
	}
	eb, err := StartExtBridge(b, b.ExtPort())
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()
	eb.SetHub(func() http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `{"projects":[{"ID":"p","Name":"Shop"}],"tasks":[{"ID":"t1","ProjectID":"p"},{"ID":"t2","ProjectID":"p"}],"agents":[{"ID":"A","Name":"负责人","TaskID":"t1"},{"ID":"B","Name":"负责人","TaskID":"t2"}]}`)
		})
	}, "")
	dir, err := b.EnsureExtension()
	if err != nil {
		t.Fatal(err)
	}
	const debug = "25511"
	chrome := exec.Command(found[len(found)-1], "--headless=new", "--user-data-dir="+filepath.Join(home, "profile"), "--no-first-run", "--use-mock-keychain",
		"--disable-features=DisableLoadExtensionCommandLineSwitch", "--load-extension="+dir, "--remote-debugging-port="+debug, "about:blank")
	if err := chrome.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = chrome.Process.Kill(); _ = chrome.Wait() }()

	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/img") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<title>%s</title><h1>%s</h1>", r.URL.Path, r.URL.Path)
		if r.URL.Path == "/heavy" { // thousands of events at once
			for i := range 1500 {
				fmt.Fprintf(w, `<img src="/img%d"><script>console.log(%d)</script>`, i, i)
			}
			fmt.Fprint(w, "<h2>end</h2>")
		}
	}))
	defer web.Close()
	page := func(p string) map[string]any { return map[string]any{"url": web.URL + p} }
	list := map[string]any{"action": "list"}

	A, B := e2eTools(t, home, "A"), e2eTools(t, home, "B")
	A.call("browser_navigate", page("/a1"), "/a1")
	B.call("browser_navigate", page("/b1"), "/b1")
	// Each has its own tab: B did not take A's page.
	if l := A.call("browser_tabs", list, "/a1"); strings.Contains(l, "/b1") {
		t.Fatalf("A sees B's tab: %s", l)
	}
	if l := B.call("browser_tabs", list, "/b1"); strings.Contains(l, "/a1") {
		t.Fatalf("B sees A's tab: %s", l)
	}
	// A tab opened while both are connected.
	A.call("browser_tabs", map[string]any{"action": "new", "url": web.URL + "/a2"}, "/a2")
	B.call("browser_tabs", list, "/b1")
	A.call("browser_navigate", page("/heavy"), "heavy")
	A.call("browser_snapshot", map[string]any{}, "end")

	// It says its version as it connects.
	if x, _ := b.lastExt(); x.Version != ExtVersion() || !strings.HasPrefix(x.Origin, "chrome-extension://") {
		t.Fatalf("the extension said %+v of itself", x)
	}

	// Names of the groups, as Chrome has them.
	eb.mu.Lock()
	owners := map[string]int{}
	for _, x := range eb.tabs {
		owners[x.Owner]++
	}
	eb.mu.Unlock()
	if owners["A"] != 2 || owners["B"] != 1 {
		t.Fatalf("tabs by conversation: %v", owners)
	}

	// The extension's worker ends, as Chrome ends it when idle; its
	// debuggers stay on. Both go on where they were.
	var ts []struct{ ID, Type string }
	res, err := http.Get("http://127.0.0.1:" + debug + "/json/list")
	if err != nil {
		t.Fatal(err)
	}
	_ = json.NewDecoder(res.Body).Decode(&ts)
	res.Body.Close()
	for _, x := range ts {
		if x.Type == "service_worker" {
			if res, err := http.Get("http://127.0.0.1:" + debug + "/json/close/" + x.ID); err == nil {
				res.Body.Close()
			}
		}
	}
	time.Sleep(time.Second)
	B.call("browser_snapshot", map[string]any{}, "/b1")
	A.call("browser_navigate", page("/a3"), "/a3")
	B.call("browser_navigate", page("/b2"), "/b2")
	A.call("browser_tabs", map[string]any{"action": "new", "url": web.URL + "/a4"}, "/a4")

	// The page has the border and nothing on it that takes a click; the
	// setting takes the border away.
	const drawn = `() => { const h = document.getElementById('__paddock_control_host'); return h ? 'border:' + h.shadowRoot.querySelectorAll('.pd-frame').length + ' buttons:' + h.shadowRoot.querySelectorAll('button').length : 'nothing'; }`
	A.call("browser_evaluate", map[string]any{"function": drawn}, "border:1 buttons:0")
	off := false
	if err := b.SaveSettings(Settings{Mode: ModeExtension, Port: 23456, ControlOverlay: &off}); err != nil {
		t.Fatal(err)
	}
	eb.tellOverlay(false)
	time.Sleep(500 * time.Millisecond)
	A.call("browser_evaluate", map[string]any{"function": drawn}, "nothing")

	// A page showing a dialog answers nothing until it is closed.
	A.call("browser_evaluate", map[string]any{"function": "() => { setTimeout(() => alert('hi'), 30) }"}, "")
	time.Sleep(200 * time.Millisecond)
	A.call("browser_handle_dialog", map[string]any{"accept": true}, "")
	A.call("browser_snapshot", map[string]any{}, "/a4")

	// A page whose script never ends: the call ends by itself, and the other
	// conversation does not notice.
	defer func(d, c time.Duration) { callBound, codeBound = d, c }(callBound, codeBound)
	callBound, codeBound = 3*time.Second, 3*time.Second
	A.call("browser_evaluate", map[string]any{"function": "() => { for (;;) {} }"}, gaveUp)
	callBound = 15 * time.Second
	B.call("browser_navigate", page("/b3"), "/b3")

	// Cancel in Chrome's debugging bar (headless has none: what Chrome tells
	// the extension then): the agents stop, and stay stopped.
	res, err = http.Get("http://127.0.0.1:" + debug + "/json/list")
	if err != nil {
		t.Fatal(err)
	}
	var ws []struct{ Type, WebSocketDebuggerURL string }
	_ = json.NewDecoder(res.Body).Decode(&ws)
	res.Body.Close()
	for _, x := range ws {
		if x.Type == "service_worker" {
			if err := evalJS(t.Context(), x.WebSocketDebuggerURL, `detached({tabId: [...attachedTabs][0]}, 'canceled_by_user'); true`, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := 0; i < 50 && !b.Stopped(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if !b.Stopped() {
		t.Fatal("Cancel did not stop the agents")
	}
	B.call("browser_navigate", page("/b4"), stoppedBy)
}
