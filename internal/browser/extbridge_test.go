package browser

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestEnsureExtensionMaterializesMV3AndConfig(t *testing.T) {
	b := New(t.TempDir())
	dir, err := b.EnsureExtension()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"manifest.json", "background.js", "content.js", "popup.html", "popup.js", "popup.css", "config.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"tabGroups"`) || !strings.Contains(string(raw), `"debugger"`) {
		t.Fatalf("manifest missing required tabGroups/debugger permissions: %s", raw)
	}
	cfgRaw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		BridgeURL string `json:"bridgeUrl"`
		Token     string `json:"token"`
	}
	if err := json.Unmarshal(cfgRaw, &cfg); err != nil || !strings.HasPrefix(cfg.BridgeURL, "ws://127.0.0.1:") || len(cfg.Token) < 32 {
		t.Fatalf("unexpected config.json: %s", cfgRaw)
	}
}

func TestExtBridgeAuthOriginCDPAndStop(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	b := New(t.TempDir())
	eb, err := StartExtBridge(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()
	tok, err := b.ExtToken()
	if err != nil {
		t.Fatal(err)
	}

	// Disconnected -> /json/version returns 503.
	res, err := http.Get(eb.Endpoint() + "/json/version")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when disconnected, got %d", res.StatusCode)
	}

	// Non-extension browser origin is rejected with 403 (prevents CSWSH).
	_, resp, err := websocket.Dial(ctx, eb.ExtWSURL()+"?token="+tok, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"https://evil.example"}},
	})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for web origin, got err=%v resp=%v", err, resp)
	}

	// Wrong token is rejected with 401.
	_, resp, err = websocket.Dial(ctx, eb.ExtWSURL()+"?token=wrong", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"chrome-extension://abcdefghijklmnop"}},
	})
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad token, got err=%v resp=%v", err, resp)
	}

	// Valid chrome-extension:// origin + token connects cleanly.
	extConn, _, err := websocket.Dial(ctx, eb.ExtWSURL()+"?token="+tok, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"chrome-extension://abcdefghijklmnop"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer extConn.CloseNow()

	// Simulated extension background loop handling list_tabs, new_tab, cdp.
	go func() {
		tabs := []TabInfo{{ID: "42", Title: "GitHub", URL: "https://github.com"}}
		initSnap, _ := json.Marshal(extMsg{Type: "tabs", Tabs: tabs})
		_ = extConn.Write(ctx, websocket.MessageText, initSnap)
		for {
			_, data, err := extConn.Read(ctx)
			if err != nil {
				return
			}
			var msg extMsg
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "list_tabs":
				out, _ := json.Marshal(extMsg{Type: "list_tabs_result", ReqID: msg.ReqID, Tabs: tabs})
				_ = extConn.Write(ctx, websocket.MessageText, out)
			case "new_tab":
				nt := TabInfo{ID: "99", Title: "New Tab", URL: msg.URL}
				tabs = append(tabs, nt)
				out, _ := json.Marshal(extMsg{Type: "new_tab_result", ReqID: msg.ReqID, Tab: &nt})
				_ = extConn.Write(ctx, websocket.MessageText, out)
			case "cdp":
				out, _ := json.Marshal(extMsg{
					Type:   "cdp_result",
					ReqID:  msg.ReqID,
					Result: json.RawMessage(`{"result":{"type":"string","value":"ok-from-group-tab"}}`),
				})
				_ = extConn.Write(ctx, websocket.MessageText, out)
			}
		}
	}()

	// Wait until bridge sees extension connected.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && (!eb.Connected() || eb.TabCount() == 0) {
		time.Sleep(20 * time.Millisecond)
	}
	if !eb.Connected() || eb.TabCount() != 1 {
		t.Fatalf("bridge not ready: connected=%v tabs=%d", eb.Connected(), eb.TabCount())
	}

	// /json/list exposes only the Paddock group's tab.
	res, err = http.Get(eb.Endpoint() + "/json/list")
	if err != nil {
		t.Fatal(err)
	}
	var listed []Tab
	if err := json.NewDecoder(res.Body).Decode(&listed); err != nil || len(listed) != 1 || listed[0].ID != "42" {
		t.Fatalf("unexpected /json/list: %+v err=%v", listed, err)
	}
	res.Body.Close()

	// Page CDP WebSocket forwards commands to extension.
	cdpConn, err := dialCDP(ctx, listed[0].WebSocket)
	if err != nil {
		t.Fatal(err)
	}
	defer cdpConn.close()
	var evalRes struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if err := cdpConn.call(ctx, "Runtime.evaluate", map[string]any{"expression": "1+1"}, &evalRes); err != nil {
		t.Fatal(err)
	}
	if evalRes.Result.Value != "ok-from-group-tab" {
		t.Fatalf("unexpected CDP reply: %+v", evalRes)
	}

	// Extension sends user_stopped -> b.Stopped() becomes true and CDP calls are blocked.
	stopMsg, _ := json.Marshal(extMsg{Type: "user_stopped"})
	_ = extConn.Write(ctx, websocket.MessageText, stopMsg)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !b.Stopped() {
		time.Sleep(20 * time.Millisecond)
	}
	if !b.Stopped() {
		t.Fatal("expected user_stopped to persist browser stopped state")
	}
	if err := cdpConn.call(ctx, "Runtime.evaluate", map[string]any{"expression": "1+1"}, &evalRes); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Fatalf("expected stopped error on CDP call, got %v", err)
	}
}

func TestAPIExtensionModeSwitch(t *testing.T) {
	home := t.TempDir()
	api := NewAPI(home)
	defer api.Close()
	mux := http.NewServeMux()
	api.Routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/v1/browser/settings", strings.NewReader(`{"mode":"extension"}`))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("status=%d", res.StatusCode)
	}
	var st Status
	if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	if st.Mode != ModeExtension || st.ExtensionDir == "" {
		t.Fatalf("unexpected status: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(st.ExtensionDir, "manifest.json")); err != nil {
		t.Fatalf("extension not materialized on mode switch: %v", err)
	}
}
