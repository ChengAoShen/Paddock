package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"paddock/internal/agentcfg"
	"paddock/internal/claudeauth"
)

const extOrigin = "chrome-extension://abcdefghijklmnop"

// fakeHub is the Hub's API as the side panel's routes see it: each call
// recorded, with the headers it came with.
type fakeHub struct {
	mu    sync.Mutex
	calls []string
	hdrs  []http.Header
	team  map[string]any
	mux   *http.ServeMux
}

func newFakeHub() *fakeHub {
	f := &fakeHub{mux: http.NewServeMux()}
	rec := func(r *http.Request) {
		f.mu.Lock()
		f.calls = append(f.calls, r.Method+" "+r.URL.Path)
		f.hdrs = append(f.hdrs, r.Header.Clone())
		f.mu.Unlock()
	}
	ok := func(w http.ResponseWriter, r *http.Request) {
		rec(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}
	for _, p := range []string{"GET /v1/secretary", "GET /v1/sessions/{id}", "POST /v1/sessions/{id}/prompt",
		"POST /v1/sessions/{id}/cancel", "POST /v1/approvals/{id}", "GET /v1/teams", "PUT /v1/defaults/{agent}",
		"PUT /v1/browser/settings", "GET /v1/sessions/{id}/files", "DELETE /v1/conversations/{id}"} {
		f.mux.HandleFunc(p, ok)
	}
	f.mux.HandleFunc("GET /v1/snapshot", func(w http.ResponseWriter, r *http.Request) {
		rec(r)
		_, _ = w.Write([]byte(`{"projects":[{"ID":"p1","Name":"Paddock","Repo":"/src/paddock"},{"ID":"p2","Name":"No folder","Repo":""}],"tasks":[],"agents":[]}`))
	})
	f.mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		rec(r)
		_, _ = w.Write([]byte(`[
			{"id":"codex","name":"Codex","installed":true,"defaults":{"model":"codex/gpt-6.2-sol"},"reported":{"models":[{"value":"gpt-6.2"}]}},
			{"id":"claude","name":"Claude Code","installed":true,"defaults":{"device":"laptop"}},
			{"id":"kimi","name":"Kimi","installed":false},
			{"id":"pool-only","name":"Pool only","installed":true,"gateway_only":true}]`))
	})
	f.mux.HandleFunc("GET /v1/sessions/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		rec(r)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "id: 1\ndata: {\"seq\":1,\"kind\":\"prompt\"}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done() // a stream stays open: what was written must arrive now
	})
	f.mux.HandleFunc("POST /v1/teams", func(w http.ResponseWriter, r *http.Request) {
		rec(r)
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.team = req
		f.mu.Unlock()
		_, _ = w.Write([]byte(`{"id":"t1","lead":"s-lead","status":"working"}`))
	})
	return f
}

func (f *fakeHub) called(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == call {
			return true
		}
	}
	return false
}

func startPanel(t *testing.T) (*ExtBridge, *fakeHub, string) {
	t.Helper()
	b := New(t.TempDir())
	eb, err := StartExtBridge(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(eb.Close)
	tok, err := b.ExtToken()
	if err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"zz/model-b"},{"id":"codex/gpt-6.2-sol"},{"id":"group/coding"}]}`))
	}))
	t.Cleanup(gw.Close)
	hub := newFakeHub()
	eb.SetHub(func() http.Handler { return hub.mux }, gw.URL)
	return eb, hub, tok
}

type panelReq struct {
	method, path, body, origin, token, host string
}

func doPanel(t *testing.T, eb *ExtBridge, p panelReq) (int, string) {
	t.Helper()
	if p.method == "" {
		p.method = http.MethodGet
	}
	req, _ := http.NewRequest(p.method, eb.Endpoint()+p.path, strings.NewReader(p.body))
	if p.origin != "" {
		req.Header.Set("Origin", p.origin)
	}
	if p.token != "" {
		req.Header.Set(panelTokenHeader, p.token)
	}
	if p.host != "" {
		req.Host = p.host
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("%s %s: CORS header sent: %q", p.method, p.path, res.Header.Get("Access-Control-Allow-Origin"))
	}
	return res.StatusCode, string(b)
}

// Every /panel/ route needs the pairing token, a loopback Host and no
// Origin but an extension's.
func TestPanelAuth(t *testing.T) {
	eb, hub, tok := startPanel(t)
	for _, path := range []string{"/panel/hub/snapshot", "/panel/options", "/panel/driver?tab=1"} {
		cases := []struct {
			name string
			p    panelReq
			want int
		}{
			{"no token", panelReq{path: path, origin: extOrigin}, http.StatusUnauthorized},
			{"wrong token", panelReq{path: path, origin: extOrigin, token: strings.Repeat("0", len(tok))}, http.StatusUnauthorized},
			{"web origin", panelReq{path: path, origin: "https://evil.example", token: tok}, http.StatusForbidden},
			{"null origin", panelReq{path: path, origin: "null", token: tok}, http.StatusForbidden},
			{"rebound host", panelReq{path: path, origin: extOrigin, token: tok, host: "evil.example:80"}, http.StatusForbidden},
			{"extension", panelReq{path: path, origin: extOrigin, token: tok}, http.StatusOK},
			{"no origin (a local program with the token)", panelReq{path: path, token: tok}, http.StatusOK},
		}
		for _, c := range cases {
			if got, body := doPanel(t, eb, c.p); got != c.want {
				t.Errorf("%s %s: %d (%s), want %d", path, c.name, got, body, c.want)
			}
		}
	}
	// The token and the Origin never reach the Hub.
	hub.mu.Lock()
	defer hub.mu.Unlock()
	for _, h := range hub.hdrs {
		if h.Get("Origin") != "" || h.Get(panelTokenHeader) != "" {
			t.Errorf("forwarded headers: %v", h)
		}
	}
}

// Only the panel's few routes reach the Hub.
func TestPanelHubAllowlist(t *testing.T) {
	eb, hub, tok := startPanel(t)
	allowed := []panelReq{
		{path: "/panel/hub/snapshot"},
		{path: "/panel/hub/secretary"},
		{path: "/panel/hub/sessions/s1"},
		{method: "POST", path: "/panel/hub/sessions/s1/prompt", body: `{"text":"hi"}`},
		{method: "POST", path: "/panel/hub/sessions/s1/cancel"},
		{method: "POST", path: "/panel/hub/approvals/a1", body: `{"option_id":"allow"}`},
	}
	for _, p := range allowed {
		p.origin, p.token = extOrigin, tok
		if code, body := doPanel(t, eb, p); code != http.StatusOK {
			t.Errorf("%s %s: %d %s", p.method, p.path, code, body)
		}
	}
	for _, c := range []string{"GET /v1/snapshot", "POST /v1/sessions/s1/prompt", "POST /v1/approvals/a1"} {
		if !hub.called(c) {
			t.Errorf("%s did not reach the Hub", c)
		}
	}
	refused := []panelReq{
		{path: "/panel/hub/teams"},
		{method: "PUT", path: "/panel/hub/defaults/claude", body: `{}`},
		{method: "PUT", path: "/panel/hub/browser/settings", body: `{"agents":true}`},
		{path: "/panel/hub/sessions/s1/files"},
		{method: "DELETE", path: "/panel/hub/conversations/s1"},
		{method: "POST", path: "/panel/hub/sessions/s1/resume"},
		{method: "POST", path: "/panel/hub/sessions/s1/view", body: `{"view":"terminal"}`},
		{method: "POST", path: "/panel/hub/snapshot"},
		{path: "/panel/hub/sessions/s1/../../teams"},
		{path: "/panel/hub/sessions%2Fs1%2F..%2F..%2Fteams"},
	}
	for _, p := range refused {
		p.origin, p.token = extOrigin, tok
		if code, _ := doPanel(t, eb, p); code == http.StatusOK {
			t.Errorf("%s %s reached the Hub", p.method, p.path)
		}
	}
	for _, c := range []string{"GET /v1/teams", "PUT /v1/defaults/claude", "PUT /v1/browser/settings", "GET /v1/sessions/s1/files", "DELETE /v1/conversations/s1"} {
		if hub.called(c) {
			t.Errorf("refused route %s reached the Hub", c)
		}
	}
}

// A message to a stopped conversation resumes it first, and one in
// terminal mode comes back to the conversation, as in the app (there is no
// Resume: a message resumes).
func TestPanelPromptResumes(t *testing.T) {
	eb, _, tok := startPanel(t)
	var mu sync.Mutex
	state := map[string]string{"s-stopped": "stopped", "s-term": "terminal"}
	var got []string
	fake := http.NewServeMux()
	fake.HandleFunc("POST /v1/sessions/{id}/prompt", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		switch state[id] {
		case "terminal":
			writeErr(w, http.StatusBadRequest, errors.New("session "+id+" is in terminal mode; switch it back to conversation mode first"))
		case "stopped":
			writeErr(w, http.StatusBadRequest, errors.New("session "+id+" is not running; resume it first"))
		default:
			got = append(got, id+" "+string(b))
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": "q1"})
		}
	})
	fake.HandleFunc("POST /v1/sessions/{id}/view", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		state[r.PathValue("id")] = "stopped" // out of terminal mode, the agent is not running yet
		mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{})
	})
	fake.HandleFunc("POST /v1/sessions/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		state[r.PathValue("id")] = "idle"
		mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{})
	})
	eb.SetHub(func() http.Handler { return fake }, "")
	for _, id := range []string{"s-stopped", "s-term"} {
		code, body := doPanel(t, eb, panelReq{method: "POST", path: "/panel/hub/sessions/" + id + "/prompt",
			body: `{"text":"hi"}`, origin: extOrigin, token: tok})
		if code != http.StatusOK || !strings.Contains(body, `"ok":true`) {
			t.Errorf("%s: %d %s", id, code, body)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{`s-stopped {"text":"hi"}`, `s-term {"text":"hi"}`}; !slices.Equal(got, want) {
		t.Errorf("prompts the Hub took: %q, want %q", got, want)
	}
}

// A conversation's event stream comes through as it is written.
func TestPanelEventsStream(t *testing.T) {
	eb, _, tok := startPanel(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, eb.Endpoint()+"/panel/hub/sessions/s1/events?since=0&lean=1", nil)
	req.Header.Set("Origin", extOrigin)
	req.Header.Set(panelTokenHeader, tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	if err != nil || line != "id: 1\n" {
		t.Fatalf("first line %q %v", line, err)
	}
}

func TestPanelOptions(t *testing.T) {
	eb, _, tok := startPanel(t)
	code, body := doPanel(t, eb, panelReq{path: "/panel/options", origin: extOrigin, token: tok})
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	var o PanelOptions
	if err := json.Unmarshal([]byte(body), &o); err != nil {
		t.Fatal(err)
	}
	if len(o.Projects) != 1 || o.Projects[0].Path != "/src/paddock" {
		t.Errorf("projects (only those with a folder): %+v", o.Projects)
	}
	if o.Program != "claude" || len(o.Programs) != 2 {
		t.Fatalf("programs (installed, not gateway-only; claude first): %s %+v", o.Program, o.Programs)
	}
	ids := func(p PanelProgram) []string {
		var out []string
		for _, m := range p.Models {
			out = append(out, m.ID)
		}
		return out
	}
	for _, p := range o.Programs {
		switch p.ID {
		case "codex":
			// its own models, then the pool's (groups first)
			want := "gpt-6.2 codex/gpt-6.2-sol"
			if agentcfg.TakesPoolModels("codex") {
				want = "gpt-6.2 group/coding codex/gpt-6.2-sol zz/model-b"
			}
			if got := strings.Join(ids(p), " "); got != want {
				t.Errorf("codex models %q, want %q", got, want)
			}
		case "claude":
			got := strings.Join(ids(p), " ")
			if !strings.HasPrefix(got, claudeauth.DefaultModels[0]+" ") {
				t.Errorf("claude own models %v", got)
			}
			if agentcfg.TakesPoolModels("claude") && !strings.HasSuffix(got, " group/coding codex/gpt-6.2-sol zz/model-b") {
				t.Errorf("claude pool models (groups first): %v", got)
			}
		}
	}
	// A program that takes no pool model by name gets only the one its
	// default wires, and none on its own sign-in.
	prog := ""
	for _, id := range []string{"goose", "kimi", "opencode", "qwen", "pi", "crush", "gemini"} {
		if !agentcfg.TakesPoolModels(id) {
			prog = id
			break
		}
	}
	if prog == "" {
		t.Skip("every program takes the pool's models")
	}
	pool := []string{"group/coding", "zz/model-b"}
	wired := panelOptions([]hubAgent{{ID: prog, Installed: true, Defaults: &agentcfg.Default{Model: "zz/model-b"}}}, hubSnapshot{}, pool)
	if len(wired.Programs) != 1 || len(wired.Programs[0].Models) != 1 || wired.Programs[0].Models[0] != (PanelModel{ID: "zz/model-b", Pool: true}) {
		t.Errorf("%s through the pool: %+v", prog, wired)
	}
	direct := panelOptions([]hubAgent{{ID: prog, Installed: true, Defaults: &agentcfg.Default{Model: "zz/model-b", Direct: true}}}, hubSnapshot{}, pool)
	if len(direct.Programs) != 1 || len(direct.Programs[0].Models) != 0 || direct.Program != prog {
		t.Errorf("%s direct: %+v", prog, direct)
	}
}

func TestPanelNew(t *testing.T) {
	eb, hub, tok := startPanel(t)
	sel := strings.Repeat("选中的字", 2000) // past the page block's bound
	body, _ := json.Marshal(PanelNew{Project: "/src/paddock", Program: "claude", Model: "claude-opus-5-5", Prompt: "总结这个页面\n第二行",
		Page: &PanelPage{URL: "https://example.com/a", Title: "Example", Selection: sel}, Lang: "zh-CN"})
	code, out := doPanel(t, eb, panelReq{method: "POST", path: "/panel/new", body: string(body), origin: extOrigin, token: tok})
	if code != http.StatusOK || !strings.Contains(out, `"session":"s-lead"`) {
		t.Fatalf("%d %s", code, out)
	}
	hub.mu.Lock()
	req := hub.team
	hub.mu.Unlock()
	lead, _ := req["lead"].(map[string]any)
	desc, _ := req["description"].(string)
	if req["template"] != "single" || req["dir"] != "/src/paddock" || req["auto_approve"] != false || req["worktree"] != true ||
		req["title"] != "总结这个页面" || req["lang"] != "zh" {
		t.Errorf("team request %+v", req)
	}
	if lead["agent"] != "claude" || lead["model"] != "claude-opus-5-5" || lead["role"] != "lead" || lead["device"] != "laptop" {
		t.Errorf("lead %+v", lead)
	}
	if !strings.HasPrefix(desc, "总结这个页面\n第二行\n\n当前页面") || !strings.Contains(desc, "https://example.com/a") || !strings.Contains(desc, "> 选中的字") {
		t.Errorf("description %q", desc[:min(len(desc), 300)])
	}
	if n := len(desc) - len("总结这个页面\n第二行\n\n"); n > pageContextMax+200 {
		t.Errorf("page block %d bytes, past the bound", n)
	}

	// No prompt starts too (as the app's New conversation): titled after
	// the page attached, else by the Hub.
	body, _ = json.Marshal(PanelNew{Project: "/src/paddock", Program: "claude", Page: &PanelPage{URL: "https://example.com/b", Title: "Page B"}})
	if code, out := doPanel(t, eb, panelReq{method: "POST", path: "/panel/new", body: string(body), origin: extOrigin, token: tok}); code != http.StatusOK {
		t.Fatalf("no prompt: %d %s", code, out)
	}
	hub.mu.Lock()
	if hub.team["title"] != "Page B" {
		t.Errorf("no prompt: title %v", hub.team["title"])
	}
	hub.mu.Unlock()

	for name, in := range map[string]PanelNew{
		"other folder":    {Project: "/etc", Program: "claude", Prompt: "x"},
		"not installed":   {Project: "/src/paddock", Program: "kimi", Prompt: "x"},
		"gateway only":    {Project: "/src/paddock", Program: "pool-only", Prompt: "x"},
		"model not given": {Project: "/src/paddock", Program: "codex", Model: "other/not-offered", Prompt: "x"},
	} {
		body, _ := json.Marshal(in)
		if code, out := doPanel(t, eb, panelReq{method: "POST", path: "/panel/new", body: string(body), origin: extOrigin, token: tok}); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, code, out)
		}
	}
	// Without the token nothing starts.
	hub.mu.Lock()
	hub.team = nil
	hub.mu.Unlock()
	if code, _ := doPanel(t, eb, panelReq{method: "POST", path: "/panel/new", body: string(body), origin: extOrigin}); code != http.StatusUnauthorized || hub.team != nil {
		t.Errorf("no token: %d %v", code, hub.team)
	}
}

// fakeExtension answers the bridge as the extension's background does,
// with tab 42 in the Paddock group.
func fakeExtension(ctx context.Context, t *testing.T, eb *ExtBridge, tok string) {
	t.Helper()
	conn, _, err := websocket.Dial(ctx, eb.ExtWSURL()+"?token="+tok, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{extOrigin}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	tabs := []TabInfo{{ID: "42", Title: "Example", URL: "https://example.com"}}
	snap, _ := json.Marshal(extMsg{Type: "tabs", Tabs: tabs})
	_ = conn.Write(ctx, websocket.MessageText, snap)
	go func() {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var msg extMsg
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			var out extMsg
			switch msg.Type {
			case "list_tabs":
				out = extMsg{Type: "list_tabs_result", ReqID: msg.ReqID, Tabs: tabs}
			case "cdp":
				out = extMsg{Type: "cdp_result", ReqID: msg.ReqID, Result: json.RawMessage(`{}`)}
			default:
				continue
			}
			b, _ := json.Marshal(out)
			_ = conn.Write(ctx, websocket.MessageText, b)
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && eb.TabCount() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
}

// A session's tools reach the browser under /s/<session>: the bridge then
// tells the panel which conversation drives the tab.
func TestPanelDriver(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	eb, _, tok := startPanel(t)
	fakeExtension(ctx, t, eb, tok)

	driver := func() map[string]any {
		code, body := doPanel(t, eb, panelReq{path: "/panel/driver?tab=42", origin: extOrigin, token: tok})
		var out map[string]any
		if code != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("driver: %d %s", code, body)
		}
		return out
	}

	// /json/version under /s/S1 (with Playwright's trailing slash) points
	// at the session's own WebSocket.
	res, err := http.Get(eb.Endpoint() + "/s/S1/json/version/")
	if err != nil {
		t.Fatal(err)
	}
	var v Version
	_ = json.NewDecoder(res.Body).Decode(&v)
	res.Body.Close()
	if !strings.HasSuffix(v.WebSocket, "/s/S1/devtools/browser/ext") {
		t.Fatalf("version ws %q", v.WebSocket)
	}
	res, err = http.Get(eb.Endpoint() + "/s/S1/json/list")
	if err != nil {
		t.Fatal(err)
	}
	var listed []Tab
	_ = json.NewDecoder(res.Body).Decode(&listed)
	res.Body.Close()
	if len(listed) != 1 || !strings.Contains(listed[0].WebSocket, "/s/S1/devtools/page/42") {
		t.Fatalf("list %+v", listed)
	}

	// The unprefixed endpoint still works and names no one.
	plain, err := dialCDP(ctx, "ws://"+eb.Addr()+"/devtools/page/42")
	if err != nil {
		t.Fatal(err)
	}
	defer plain.close()
	if err := plain.call(ctx, "Runtime.evaluate", map[string]any{"expression": "1"}, nil); err != nil {
		t.Fatal(err)
	}
	if d := driver(); d["session"] != nil {
		t.Fatalf("unprefixed drive named %v", d)
	}

	c, err := dialCDP(ctx, listed[0].WebSocket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	// Setting up on attach is not driving.
	if err := c.call(ctx, "Page.enable", nil, nil); err != nil {
		t.Fatal(err)
	}
	if d := driver(); d["session"] != nil {
		t.Fatalf("setup named a driver: %v", d)
	}
	if err := c.call(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mousePressed"}, nil); err != nil {
		t.Fatal(err)
	}
	if d := driver(); d["session"] != "S1" || d["method"] != "Input.dispatchMouseEvent" {
		t.Fatalf("driver %v", d)
	}
	// Another tab, or one gone stale, has none.
	if _, ok := eb.Driver("7"); ok {
		t.Error("tab 7 has a driver")
	}
	eb.panel.mu.Lock()
	m := eb.panel.drivers["42"]
	m.At = time.Now().Add(-driverFresh - time.Second)
	eb.panel.drivers["42"] = m
	eb.panel.mu.Unlock()
	if d := driver(); d["session"] != nil {
		t.Fatalf("stale driver %v", d)
	}
}

// Web pages cannot reach the CDP endpoints (they could drive the Paddock
// group's tabs): a web Origin or a rebound Host is refused.
func TestExtBridgeRefusesWebPages(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	eb, _, _ := startPanel(t)
	for _, path := range []string{"/json/version", "/json/list", "/s/S1/json/version", "/panel/options"} {
		code, _ := doPanel(t, eb, panelReq{path: path, origin: "https://evil.example"})
		if code != http.StatusForbidden {
			t.Errorf("%s with a web origin: %d", path, code)
		}
		code, _ = doPanel(t, eb, panelReq{path: path, host: "evil.example"})
		if code != http.StatusForbidden {
			t.Errorf("%s with a rebound host: %d", path, code)
		}
	}
	for _, path := range []string{"/devtools/browser/ext", "/devtools/page/42", "/s/S1/devtools/browser/ext"} {
		_, resp, err := websocket.Dial(ctx, "ws://"+eb.Addr()+path, &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{"https://evil.example"}},
		})
		if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s websocket from a web page: err=%v resp=%v", path, err, resp)
		}
	}
}

func TestMCPCommandNamesSession(t *testing.T) {
	b := New(t.TempDir())
	if got := b.MCPCommandFor("S1"); strings.Contains(got[len(got)-1], "/s/") {
		t.Errorf("dedicated mode: %v", got)
	}
	if err := b.SaveSettings(Settings{Mode: ModeExtension}); err != nil {
		t.Fatal(err)
	}
	got := b.MCPCommandFor("S1")
	if ep := got[len(got)-1]; ep != b.ExtEndpoint()+"/s/S1" {
		t.Errorf("extension mode endpoint %q", ep)
	}
	if got := b.MCPCommand(); got[len(got)-1] != b.ExtEndpoint() {
		t.Errorf("no session: %v", got)
	}
}

// The extension ships the side panel and declares it.
func TestExtensionHasSidePanel(t *testing.T) {
	dir, err := New(t.TempDir()).EnsureExtension()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sidepanel.html", "sidepanel.js", "sidepanel.css", "i18n.js"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	var m struct {
		Permissions []string `json:"permissions"`
		SidePanel   struct {
			DefaultPath string `json:"default_path"`
		} `json:"side_panel"`
	}
	if err := json.Unmarshal(raw, &m); err != nil || !slices.Contains(m.Permissions, "sidePanel") || m.SidePanel.DefaultPath != "sidepanel.html" {
		t.Errorf("manifest: %s", raw)
	}
}

// The side panel's gateway is the home's (gateway.json), unless given.
func TestPanelGatewayOfHome(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "gateway.json"), []byte(`{"listen":"127.0.0.1:6535"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := NewAPI(home)
	if got := a.gatewayOf(New(home)); got != "http://127.0.0.1:6535" {
		t.Errorf("gateway %q", got)
	}
	a.Gateway = "http://127.0.0.1:1"
	if got := a.gatewayOf(New(home)); got != "http://127.0.0.1:1" {
		t.Errorf("given gateway %q", got)
	}
}
