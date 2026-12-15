package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/config/hometest"
)

// freePort is a loopback port nothing listens on.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestCandidates(t *testing.T) {
	env := map[string]string{"HOME": "/Users/x", "ProgramFiles": `C:\Program Files`, "LOCALAPPDATA": `C:\Users\x\AppData\Local`}
	get := func(k string) string { return env[k] }
	has := func(list []Install, path string) bool {
		for _, c := range list {
			if c.Path == path {
				return true
			}
		}
		return false
	}
	mac := Candidates("darwin", get)
	if mac[0].Path != "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" {
		t.Errorf("darwin first %q", mac[0].Path)
	}
	for _, p := range []string{"/Users/x/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser", "/Applications/Chromium.app/Contents/MacOS/Chromium"} {
		if !has(mac, p) {
			t.Errorf("darwin: no %q", p)
		}
	}
	win := Candidates("windows", get)
	for _, p := range []string{`C:\Program Files\Google\Chrome\Application\chrome.exe`, `C:\Users\x\AppData\Local\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`, `C:\Users\x\AppData\Local\BraveSoftware\Brave-Browser\Application\brave.exe`} {
		if !has(win, p) {
			t.Errorf("windows: no %q", p)
		}
	}
	lin := Candidates("linux", get)
	for _, p := range []string{"google-chrome", "microsoft-edge", "chromium", "chromium-browser", "brave-browser"} {
		if !has(lin, p) {
			t.Errorf("linux: no %q", p)
		}
	}
}

func TestSettings(t *testing.T) {
	home := t.TempDir()
	b := New(home)
	// A home that is not the default one has a port of its own.
	if !b.Settings.AgentsOn() || b.Port() <= DefaultPort || b.Port() > DefaultPort+500 || b.Port() != New(home).Port() {
		t.Fatalf("defaults: %+v port %d", b.Settings, b.Port())
	}
	if b.Profile() != filepath.Join(home, "browser", "profile") {
		t.Errorf("profile %q", b.Profile())
	}
	off := false
	if err := b.SaveSettings(Settings{Agents: &off, Port: 9444}); err != nil {
		t.Fatal(err)
	}
	b = New(home)
	if b.Settings.AgentsOn() || b.Endpoint() != "http://127.0.0.1:9444" {
		t.Errorf("saved: %+v %s", b.Settings, b.Endpoint())
	}
	t.Setenv("PATH", t.TempDir()) // no playwright-mcp installed
	if got := b.MCPCommand(); strings.Join(got, " ") != "npx -y @playwright/mcp@0.0.86 --cdp-endpoint http://127.0.0.1:9444" {
		t.Errorf("mcp command %q", got)
	}
}

func notInstalled() (Install, error) { return Install{}, ErrNotInstalled }

func TestEnsureNotInstalled(t *testing.T) {
	b := New(t.TempDir())
	b.Settings.Port = freePort(t)
	b.Find = notInstalled
	if b.Running(context.Background()) != nil {
		t.Fatal("running on a free port")
	}
	if err := b.Ensure(context.Background()); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("Ensure: %v", err)
	}
}

// The fake MCP server (the test binary): it answers every request with
// its method.
func TestMain(m *testing.M) {
	if v := os.Getenv("BROWSER_FAKE_CHROME"); v != "" {
		fakeChromeMain(v) // lifetime_test.go
		return
	}
	if v := os.Getenv("BROWSER_FAKE_MCP"); v != "" {
		if v == "slow" {
			time.Sleep(time.Second) // npx still asking a registry that does not answer
		}
		r := bufio.NewReader(os.Stdin)
		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				os.Exit(0)
			}
			var msg struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			_ = json.Unmarshal(line, &msg)
			fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":{"echo":%q}}`+"\n", msg.ID, msg.Method)
		}
	}
	os.Exit(hometest.Run(m))
}

func TestServeMCPWithoutBrowser(t *testing.T) {
	t.Setenv("BROWSER_FAKE_MCP", "1")
	b := New(t.TempDir())
	b.Settings.Port = freePort(t)
	b.Find = notInstalled
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- b.ServeMCP(context.Background(), inR, outW, []string{os.Args[0], "-test.run=^$"})
		outW.Close()
	}()
	out := bufio.NewReader(outR)
	read := func() map[string]any {
		line, err := out.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		return m
	}
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if m := read(); m["result"].(map[string]any)["echo"] != "initialize" {
		t.Errorf("initialize not passed on: %v", m)
	}
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"browser_navigate"}}`)
	m := read()
	res := m["result"].(map[string]any)
	if m["id"] != float64(2) || res["isError"] != true || !strings.Contains(fmt.Sprint(res["content"]), "no Chrome, Edge, Chromium or Brave") {
		t.Errorf("tool call without a browser: %v", m)
	}
	inW.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("ServeMCP: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ServeMCP did not end")
	}
}

// TestRealBrowser starts an installed browser headless, with a profile in
// a temporary directory (never the person's), lists its tabs and captures
// one. It skips when no browser is installed.
func TestRealBrowser(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	inst, err := Find()
	if err != nil {
		t.Skip(err)
	}
	b := New(t.TempDir())
	b.Settings.Port = freePort(t)
	b.Args = []string{"--headless=new", "--window-size=800,600"}
	ctx := context.Background()
	if err := b.Ensure(ctx); err != nil {
		t.Fatalf("%s: %v", inst.Name, err)
	}
	t.Cleanup(func() {
		_ = b.Quit(context.Background())
		time.Sleep(500 * time.Millisecond) // its last writes to the profile
	})
	if err := b.Ensure(ctx); err != nil { // reused
		t.Fatal(err)
	}
	if err := b.Open(ctx); err != nil {
		t.Fatal(err)
	}
	tabs, err := b.Tabs(ctx)
	if err != nil || len(tabs) == 0 {
		t.Fatalf("tabs %v %v", tabs, err)
	}
	if err := b.Activate(ctx, tabs[0].ID); err != nil {
		t.Error(err)
	}
	img, err := b.Thumbnail(ctx, tabs[0], 320)
	if err != nil {
		t.Fatal(err)
	}
	if len(img) < 100 || img[0] != 0xFF || img[1] != 0xD8 {
		t.Errorf("not a JPEG: %d bytes", len(img))
	}
	if _, err := os.Stat(filepath.Join(b.Profile(), "Default")); err != nil {
		t.Errorf("profile not in the temporary home: %v", err)
	}
}

// TestServeMCPSlowStart: a server that does not answer initialize within
// startBound leaves the agent with an answer and no tools at once; its
// late answers are dropped.
func TestServeMCPSlowStart(t *testing.T) {
	t.Setenv("BROWSER_FAKE_MCP", "slow")
	old := startBound
	startBound = 100 * time.Millisecond
	defer func() { startBound = old }()
	b := New(t.TempDir())
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go func() {
		_ = b.ServeMCP(context.Background(), inR, outW, []string{os.Args[0], "-test.run=^$"})
		outW.Close()
	}()
	out := bufio.NewReader(outR)
	read := func() map[string]any {
		line, err := out.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		_ = json.Unmarshal(line, &m)
		return m
	}
	start := time.Now()
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
	m := read()
	res, _ := m["result"].(map[string]any)
	if res == nil || res["echo"] != nil || res["protocolVersion"] != "2025-03-26" || time.Since(start) > 900*time.Millisecond {
		t.Fatalf("initialize after %v: %v", time.Since(start), m)
	}
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	m = read()
	if m["id"] != float64(2) || fmt.Sprint(m["result"]) != "map[tools:[]]" {
		t.Fatalf("tools/list: %v", m)
	}
	// The server wakes up: its answers to 1 and 2 are not passed on, a
	// new request's is.
	time.Sleep(1500 * time.Millisecond)
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","id":3,"method":"ping"}`)
	if m = read(); m["id"] != float64(3) {
		t.Fatalf("after the late start: %v", m)
	}
	inW.Close()
}
