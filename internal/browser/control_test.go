package browser

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func boolPtr(v bool) *bool { return &v }

// startFakeBrowserCDP spins up a minimal loopback HTTP + WebSocket server
// speaking Chrome's /json/version, /json/list, and CDP Runtime.evaluate.
func startFakeBrowserCDP(t *testing.T, pageStopped *bool) (*Browser, *[]string, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var exprs []string

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json/version":
			_ = json.NewEncoder(w).Encode(Version{
				Browser:   "FakeChrome/1.0",
				WebSocket: "ws://" + r.Host + "/devtools/browser/1",
			})
		case "/json/list":
			_ = json.NewEncoder(w).Encode([]Tab{{
				ID:        "T1",
				Type:      "page",
				Title:     "Example",
				URL:       "https://example.com",
				WebSocket: "ws://" + r.Host + "/devtools/page/T1",
			}})
		case "/devtools/page/T1":
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close(websocket.StatusNormalClosure, "")
			for {
				_, data, err := conn.Read(r.Context())
				if err != nil {
					return
				}
				var req struct {
					ID     int    `json:"id"`
					Method string `json:"method"`
					Params struct {
						Expression string `json:"expression"`
					} `json:"params"`
				}
				if json.Unmarshal(data, &req) != nil {
					continue
				}
				mu.Lock()
				exprs = append(exprs, req.Params.Expression)
				stopped := pageStopped != nil && *pageStopped
				mu.Unlock()
				var val any = true
				if strings.Contains(req.Params.Expression, "__paddockStopped") && !strings.Contains(req.Params.Expression, "HOST_ID") {
					val = stopped
				}
				resp, _ := json.Marshal(map[string]any{
					"id": req.ID,
					"result": map[string]any{
						"result": map[string]any{"type": "boolean", "value": val},
					},
				})
				if err := conn.Write(r.Context(), websocket.MessageText, resp); err != nil {
					return
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	u, _ := url.Parse(srv.URL)
	_, portStr, _ := net.SplitHostPort(u.Host)
	port, _ := strconv.Atoi(portStr)

	home := t.TempDir()
	b := New(home)
	if err := b.SaveSettings(Settings{Port: port}); err != nil {
		t.Fatal(err)
	}
	return b, &exprs, &mu
}

func TestControlSettingsDefaultsAndPersistence(t *testing.T) {
	home := t.TempDir()
	b := New(home)
	if !b.Settings.AgentsOn() || !b.Settings.OverlayOn() || b.Settings.HumanLikeOn() {
		t.Fatalf("unexpected defaults: agents=%v overlay=%v human=%v",
			b.Settings.AgentsOn(), b.Settings.OverlayOn(), b.Settings.HumanLikeOn())
	}
	if err := b.SaveSettings(Settings{
		Agents:         boolPtr(true),
		ControlOverlay: boolPtr(false),
		HumanLike:      boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}
	reloaded := New(home)
	if reloaded.Settings.OverlayOn() || !reloaded.Settings.HumanLikeOn() {
		t.Fatalf("settings not persisted: overlay=%v human=%v",
			reloaded.Settings.OverlayOn(), reloaded.Settings.HumanLikeOn())
	}
}

func TestStopResumeAndInPageStopBlocksMCP(t *testing.T) {
	ctx := context.Background()
	pageStopped := false
	b, exprs, mu := startFakeBrowserCDP(t, &pageStopped)

	clickReq := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browser_click","arguments":{"x":120,"y":80}}}`)

	// Normal call injects overlay and ripple and passes through (nil reply).
	if reply := b.intercept(ctx, clickReq, nil); reply != nil {
		t.Fatalf("expected normal call to pass through, got %s", reply)
	}
	mu.Lock()
	joined := strings.Join(*exprs, "\n")
	mu.Unlock()
	if !strings.Contains(joined, "__paddock_control_host") {
		t.Fatalf("expected control overlay injection, got exprs: %s", joined)
	}
	if !strings.Contains(joined, "__paddockRipple(120, 80)") {
		t.Fatalf("expected click ripple at (120, 80), got exprs: %s", joined)
	}

	// Simulate user clicking the in-page Stop button.
	mu.Lock()
	pageStopped = true
	mu.Unlock()
	reply := b.intercept(ctx, clickReq, nil)
	if reply == nil || !strings.Contains(string(reply), "stopped by the user") {
		t.Fatalf("expected in-page Stop to block tool call, got %s", reply)
	}
	if !b.Stopped() {
		t.Fatal("expected in-page Stop to persist cross-process stopped state")
	}

	// Resume clears stopped state; subsequent tool calls pass through again.
	mu.Lock()
	pageStopped = false
	mu.Unlock()
	if err := b.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	if b.Stopped() {
		t.Fatal("expected Resume to clear stopped state")
	}
	if reply := b.intercept(ctx, clickReq, nil); reply != nil {
		t.Fatalf("expected call after Resume to pass through, got %s", reply)
	}
}

// In the extension mode the extension draws the overlay and owns Stop: a
// tool call, a Stop and a Resume evaluate nothing in the group's tabs.
func TestExtensionModeLeavesTabsAlone(t *testing.T) {
	ctx := context.Background()
	b, exprs, mu := startFakeBrowserCDP(t, nil)
	port := b.Settings.Port
	if port <= 1000 || port > 65000 {
		t.Skip("the fake browser's port cannot be the bridge's")
	}
	// The bridge listens 1000 above the browser's port: make it the fake's.
	if err := b.SaveSettings(Settings{Port: port - 1000, Mode: ModeExtension}); err != nil {
		t.Fatal(err)
	}
	b.reloadSettings()
	clickReq := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browser_click","arguments":{"x":120,"y":80}}}`)
	if reply := b.intercept(ctx, clickReq, nil); reply != nil {
		t.Fatalf("expected the call to pass through, got %s", reply)
	}
	if err := b.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if reply := b.intercept(ctx, clickReq, nil); reply == nil || !strings.Contains(string(reply), "stopped by the user") {
		t.Fatalf("expected Stop to block the call, got %s", reply)
	}
	if err := b.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*exprs) > 0 {
		t.Fatalf("evaluated in the extension's tabs: %q", *exprs)
	}
}

func TestHumanLikePacingInteractiveOnly(t *testing.T) {
	ctx := context.Background()
	b, _, _ := startFakeBrowserCDP(t, nil)
	if err := b.SaveSettings(Settings{
		Port:           b.Settings.Port,
		ControlOverlay: boolPtr(false),
		HumanLike:      boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}

	var slept []time.Duration
	b.paceSleep = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		return nil
	}

	// Read-only snapshot must NOT sleep.
	snapReq := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browser_snapshot","arguments":{}}}`)
	if reply := b.intercept(ctx, snapReq, nil); reply != nil {
		t.Fatalf("snapshot blocked: %s", reply)
	}
	if len(slept) != 0 {
		t.Fatalf("read-only tool should not pace, slept=%v", slept)
	}

	// Interactive click MUST sleep within 180-480ms.
	clickReq := []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"browser_click","arguments":{"ref":"e1"}}}`)
	if reply := b.intercept(ctx, clickReq, nil); reply != nil {
		t.Fatalf("click blocked: %s", reply)
	}
	if len(slept) != 1 || slept[0] < 180*time.Millisecond || slept[0] > 480*time.Millisecond {
		t.Fatalf("expected 180-480ms pacing delay, got %v", slept)
	}
}

func TestAPIStopResumeAndControlSettings(t *testing.T) {
	b, _, _ := startFakeBrowserCDP(t, nil)
	api := &API{Browser: func() *Browser { return New(b.Home) }}
	mux := http.NewServeMux()
	api.Routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	do := func(method, path, body string) Status {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s %s -> %d", method, path, res.StatusCode)
		}
		var st Status
		if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st
	}

	st := do("PUT", "/v1/browser/settings", `{"human_like":true,"control_overlay":false}`)
	if !st.HumanLike || st.ControlOverlay {
		t.Fatalf("unexpected settings status: %+v", st)
	}
	st = do("POST", "/v1/browser/stop", `{}`)
	if !st.Stopped {
		t.Fatalf("expected stopped=true, got %+v", st)
	}
	st = do("POST", "/v1/browser/resume", `{}`)
	if st.Stopped {
		t.Fatalf("expected stopped=false after resume, got %+v", st)
	}
}
