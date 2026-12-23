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

// Playwright's connectOverCDP asks GET /json/version/ (trailing slash); every
// discovery form must be routed (503 while no extension is connected, never 404).
func TestExtBridgeDiscoveryPathForms(t *testing.T) {
	eb, err := StartExtBridge(New(t.TempDir()), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()
	for _, p := range []string{"/json/version", "/json/version/", "/json", "/json/", "/json/list", "/json/list/"} {
		res, err := http.Get(eb.Endpoint() + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("GET %s: want 503 while disconnected, got %d", p, res.StatusCode)
		}
	}
	// Exact patterns: other /json/* paths must stay 404.
	for _, p := range []string{"/json/nope", "/json/version/x"} {
		res, err := http.Get(eb.Endpoint() + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: want 404, got %d", p, res.StatusCode)
		}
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
	for _, icon := range []string{"icons/icon16.png", "icons/icon48.png", "icons/icon128.png"} {
		if _, err := os.Stat(filepath.Join(st.ExtensionDir, filepath.FromSlash(icon))); err != nil {
			t.Fatalf("missing materialized icon %s: %v", icon, err)
		}
	}
	manifestBytes, err := os.ReadFile(filepath.Join(st.ExtensionDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(manifestBytes), "content_scripts") {
		t.Fatal("manifest.json must not statically inject content_scripts on all URLs")
	}
}

func TestExtBridgePlaywrightHandshakeAndConcurrency(t *testing.T) {
	home := t.TempDir()
	b := New(home)
	eb, err := StartExtBridge(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer eb.Close()

	tok, err := b.ExtToken()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	extConn, _, err := websocket.Dial(ctx, eb.ExtWSURL()+"?token="+tok, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"chrome-extension://abcdefghijklmnop"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer extConn.CloseNow()

	// Simulated MV3 extension handling list_tabs, cdp, close_tab.
	go func() {
		for {
			_, raw, err := extConn.Read(ctx)
			if err != nil {
				return
			}
			var msg extMsg
			if json.Unmarshal(raw, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "list_tabs":
				reply, _ := json.Marshal(extMsg{
					Type:  "list_tabs_result",
					ReqID: msg.ReqID,
					Tabs:  []TabInfo{{ID: "77", Title: "App", URL: "https://example.com"}},
				})
				_ = extConn.Write(ctx, websocket.MessageText, reply)
			case "cdp":
				reply, _ := json.Marshal(extMsg{
					Type:   "cdp_result",
					ReqID:  msg.ReqID,
					Result: json.RawMessage(`{"result":{"value":"pw-ok"}}`),
				})
				_ = extConn.Write(ctx, websocket.MessageText, reply)
			case "close_tab":
				if msg.TabID != "77" {
					reply, _ := json.Marshal(extMsg{Type: "close_result", ReqID: msg.ReqID, Error: "Tab is not in the Paddock tab group"})
					_ = extConn.Write(ctx, websocket.MessageText, reply)
					continue
				}
				reply, _ := json.Marshal(extMsg{Type: "close_result", ReqID: msg.ReqID, OK: true})
				_ = extConn.Write(ctx, websocket.MessageText, reply)
			}
		}
	}()

	// Wait for connection.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !eb.Connected() {
		time.Sleep(15 * time.Millisecond)
	}

	// Connect Playwright-style browser CDP client.
	bw, _, err := websocket.Dial(ctx, "ws://"+eb.Addr()+"/devtools/browser/ext", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer bw.CloseNow()

	send := func(msg map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(msg)
		if err := bw.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatal(err)
		}
	}
	readUntil := func(match func(map[string]any) bool) map[string]any {
		t.Helper()
		for {
			_, raw, err := bw.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]any
			if json.Unmarshal(raw, &m) == nil && match(m) {
				return m
			}
		}
	}

	// 1. Target.getBrowserContexts
	send(map[string]any{"id": 1, "method": "Target.getBrowserContexts"})
	r1 := readUntil(func(m map[string]any) bool { return m["id"] == float64(1) })
	if _, ok := r1["result"]; !ok {
		t.Fatalf("missing result for getBrowserContexts: %+v", r1)
	}

	// 2. Target.setAutoAttach(autoAttach: true, flatten: true) -> emits Target.attachedToTarget
	send(map[string]any{"id": 2, "method": "Target.setAutoAttach", "params": map[string]any{"autoAttach": true, "flatten": true}})
	ev := readUntil(func(m map[string]any) bool { return m["method"] == "Target.attachedToTarget" })
	params, _ := ev["params"].(map[string]any)
	sid, _ := params["sessionId"].(string)
	if sid == "" {
		t.Fatalf("expected sessionId in Target.attachedToTarget: %+v", ev)
	}
	// Playwright detaches from a target with no browser context.
	if ti, _ := params["targetInfo"].(map[string]any); ti["browserContextId"] == nil || ti["browserContextId"] == "" {
		t.Fatalf("expected a browserContextId in the attached target's info: %+v", ev)
	}
	_ = readUntil(func(m map[string]any) bool { return m["id"] == float64(2) })

	// 3. Runtime.runIfWaitingForDebugger + Runtime.evaluate via flattened sessionId
	send(map[string]any{"id": 3, "sessionId": sid, "method": "Runtime.runIfWaitingForDebugger"})
	_ = readUntil(func(m map[string]any) bool { return m["id"] == float64(3) })

	send(map[string]any{"id": 4, "sessionId": sid, "method": "Runtime.evaluate", "params": map[string]any{"expression": "1+1"}})
	r4 := readUntil(func(m map[string]any) bool { return m["id"] == float64(4) })
	if r4["sessionId"] != sid {
		t.Fatalf("expected echoed sessionId %q, got %+v", sid, r4)
	}

	// 4. Target.closeTarget refuses non-group tab, accepts group tab.
	send(map[string]any{"id": 5, "method": "Target.closeTarget", "params": map[string]any{"targetId": "999"}})
	r5 := readUntil(func(m map[string]any) bool { return m["id"] == float64(5) })
	if r5["error"] == nil {
		t.Fatalf("expected error closing non-group tab: %+v", r5)
	}
	send(map[string]any{"id": 6, "method": "Target.closeTarget", "params": map[string]any{"targetId": "77"}})
	r6 := readUntil(func(m map[string]any) bool { return m["id"] == float64(6) })
	if r6["error"] != nil {
		t.Fatalf("unexpected error closing group tab: %+v", r6)
	}

	// 5. When stopped, Target.closeTarget and Target.activateTarget are blocked.
	if err := b.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	send(map[string]any{"id": 7, "method": "Target.closeTarget", "params": map[string]any{"targetId": "77"}})
	r7 := readUntil(func(m map[string]any) bool { return m["id"] == float64(7) })
	if r7["error"] == nil {
		t.Fatalf("expected stopped error on Target.closeTarget: %+v", r7)
	}
	send(map[string]any{"id": 8, "method": "Target.activateTarget", "params": map[string]any{"targetId": "77"}})
	r8 := readUntil(func(m map[string]any) bool { return m["id"] == float64(8) })
	if r8["error"] == nil {
		t.Fatalf("expected stopped error on Target.activateTarget: %+v", r8)
	}
}

// Playwright knows a page by its CDP target id, so the bridge names tabs to
// it by the one the extension reports and asks the extension by Chrome's
// tab id; a child session of the tab's debugger passes through both ways;
// and the tab's debugger is let go when the client's connection ends.
func TestExtBridgeTargetIDsChildSessionsAndRelease(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	extConn, _, err := websocket.Dial(ctx, eb.ExtWSURL()+"?token="+tok, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"chrome-extension://abcdefghijklmnop"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer extConn.CloseNow()
	extSend := func(m extMsg) {
		raw, _ := json.Marshal(m)
		_ = extConn.Write(ctx, websocket.MessageText, raw)
	}
	got := make(chan extMsg, 16) // what the extension was asked, but list_tabs
	go func() {
		for {
			_, raw, err := extConn.Read(ctx)
			if err != nil {
				return
			}
			var msg extMsg
			if json.Unmarshal(raw, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "list_tabs":
				extSend(extMsg{Type: "list_tabs_result", ReqID: msg.ReqID,
					Tabs: []TabInfo{{ID: "77", Title: "App", URL: "https://example.com", Target: "T77"}}})
				continue
			case "cdp":
				res, _ := json.Marshal(map[string]string{"session": msg.Session})
				extSend(extMsg{Type: "cdp_result", ReqID: msg.ReqID, Result: res})
			case "close_tab":
				extSend(extMsg{Type: "close_result", ReqID: msg.ReqID, OK: true})
			}
			got <- msg
		}
	}()
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline) && !eb.Connected(); {
		time.Sleep(15 * time.Millisecond)
	}

	bw, _, err := websocket.Dial(ctx, "ws://"+eb.Addr()+"/devtools/browser/ext", nil)
	if err != nil {
		t.Fatal(err)
	}
	send := func(msg map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(msg)
		if err := bw.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatal(err)
		}
	}
	readUntil := func(match func(map[string]any) bool) map[string]any {
		t.Helper()
		for {
			_, raw, err := bw.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]any
			if json.Unmarshal(raw, &m) == nil && match(m) {
				return m
			}
		}
	}
	asked := func(typ string) extMsg {
		t.Helper()
		for {
			select {
			case m := <-got:
				if m.Type == typ {
					return m
				}
			case <-ctx.Done():
				t.Fatalf("the extension was not asked %s", typ)
			}
		}
	}

	send(map[string]any{"id": 1, "method": "Target.setAutoAttach", "params": map[string]any{"autoAttach": true, "flatten": true}})
	ev := readUntil(func(m map[string]any) bool { return m["method"] == "Target.attachedToTarget" })
	params, _ := ev["params"].(map[string]any)
	sid, _ := params["sessionId"].(string)
	if ti, _ := params["targetInfo"].(map[string]any); ti["targetId"] != "T77" {
		t.Fatalf("the tab is not named by its target id: %+v", ev)
	}

	// A child session (an out-of-process iframe) attaches on the tab's
	// session, then its commands and events go by its own id.
	extSend(extMsg{Type: "cdp_event", TabID: "77", Method: "Target.attachedToTarget",
		Params: json.RawMessage(`{"sessionId":"child1","targetInfo":{"targetId":"F1","type":"iframe"},"waitingForDebugger":true}`)})
	if m := readUntil(func(m map[string]any) bool { return m["method"] == "Target.attachedToTarget" }); m["sessionId"] != sid {
		t.Fatalf("the child's attach did not come on the tab's session: %+v", m)
	}
	send(map[string]any{"id": 2, "sessionId": "child1", "method": "Runtime.runIfWaitingForDebugger"})
	if m := asked("cdp"); m.TabID != "77" || m.Session != "child1" {
		t.Fatalf("a child's command reached the extension as %+v", m)
	}
	if m := readUntil(func(m map[string]any) bool { return m["id"] == float64(2) }); m["sessionId"] != "child1" || m["error"] != nil {
		t.Fatalf("a child's answer: %+v", m)
	}
	extSend(extMsg{Type: "cdp_event", TabID: "77", Session: "child1", Method: "Runtime.consoleAPICalled", Params: json.RawMessage(`{}`)})
	if m := readUntil(func(m map[string]any) bool { return m["method"] == "Runtime.consoleAPICalled" }); m["sessionId"] != "child1" {
		t.Fatalf("a child's event came as %+v", m)
	}

	// The target id is taken back to the tab id.
	send(map[string]any{"id": 3, "method": "Target.closeTarget", "params": map[string]any{"targetId": "T77"}})
	if m := asked("close_tab"); m.TabID != "77" {
		t.Fatalf("closeTarget asked the extension for tab %q", m.TabID)
	}
	_ = readUntil(func(m map[string]any) bool { return m["id"] == float64(3) })

	// The client goes: the tab's debugger is let go.
	_ = bw.Close(websocket.StatusNormalClosure, "")
	if m := asked("detach"); m.TabID != "77" {
		t.Fatalf("detach asked for tab %q", m.TabID)
	}
}
