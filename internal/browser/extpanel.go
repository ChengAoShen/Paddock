package browser

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/claudeauth"
)

// The Chrome side panel ("a small Paddock") talks to the Hub only through
// this bridge, which runs inside the Hub's process:
//
//	GET  /panel/hub/snapshot                 the Project → Task → Agent tree (GET /v1/snapshot)
//	GET  /panel/hub/secretary                the secretary (GET /v1/secretary)
//	GET  /panel/hub/sessions/{id}            a conversation's meta
//	GET  /panel/hub/sessions/{id}/events     its events (SSE, ?since=&lean=1)
//	POST /panel/hub/sessions/{id}/prompt     the person's message (a stopped conversation is resumed first, as the app does)
//	POST /panel/hub/sessions/{id}/cancel     stop its turn
//	POST /panel/hub/approvals/{id}           answer an approval
//	GET  /panel/options                      what ＋新建 offers: projects, programs, their models
//	POST /panel/new                          start one agent in a project, the page attached
//	GET  /panel/driver?tab=                  the conversation driving a tab of the Paddock group
//
// Invariants:
//   - Every /panel/ request needs the pairing token in X-Paddock-Token
//     (constant-time compare), a loopback Host and no Origin but an
//     extension's (chrome-extension://). No CORS headers are sent, so web
//     pages can neither call it nor read an answer.
//   - Only the routes above reach the Hub: no teams, board, routing,
//     settings or files. The Hub's own API stays closed to the browser.
//   - Whatever the panel sends is the person's own input: it goes in as
//     the person's prompt, an agent started from it asks as any does
//     (auto_approve is never set here).

// Header the side panel sends its pairing token in.
const panelTokenHeader = "X-Paddock-Token"

// EnvSession names the session a `paddock mcp-browser` serves: in
// extension mode its CDP endpoint carries it (/s/<session>), so the
// bridge knows which conversation drives which tab.
const EnvSession = "PADDOCK_BROWSER_SESSION"

// driverFresh is how long a session counts as driving a tab after its
// last command there.
const driverFresh = 2 * time.Minute

// pageContextMax bounds the page attached to a new conversation.
const pageContextMax = 4 << 10

type panelHub struct {
	hub     func() http.Handler
	gateway string
}

type driverMark struct {
	Session string    `json:"session"`
	Method  string    `json:"method"`
	At      time.Time `json:"at"`
}

type panelState struct {
	mu      sync.Mutex
	hub     panelHub
	drivers map[string]driverMark // tab id -> last session that drove it
}

// SetHub gives the bridge the Hub's API (in process) and the gateway's
// base URL, for the side panel.
func (eb *ExtBridge) SetHub(hub func() http.Handler, gateway string) {
	eb.panel.mu.Lock()
	eb.panel.hub = panelHub{hub: hub, gateway: gateway}
	eb.panel.mu.Unlock()
}

func (eb *ExtBridge) hubHandler() (http.Handler, string) {
	eb.panel.mu.Lock()
	p := eb.panel.hub
	eb.panel.mu.Unlock()
	if p.hub == nil {
		return nil, p.gateway
	}
	return p.hub(), p.gateway
}

// guard is the bridge's first check on every request: a loopback Host
// (no DNS rebinding) and no web page's Origin. Playwright sends no Origin;
// the extension sends its own.
func guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopbackHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if !validExtOrigin(r.Header.Get("Origin")) {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// panelAuth wraps a side panel handler with the token check (the Host and
// Origin are guard's).
func (eb *ExtBridge) panelAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get(panelTokenHeader)
		if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(eb.tok)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h(w, r)
	}
}

// panelRoutes registers the side panel's and the session-scoped CDP
// routes.
func (eb *ExtBridge) panelRoutes(mux *http.ServeMux) {
	allow := http.NewServeMux()
	fwd := http.HandlerFunc(eb.forwardHub)
	for _, p := range []string{
		"GET /v1/snapshot",
		"GET /v1/secretary",
		"GET /v1/sessions/{id}",
		"GET /v1/sessions/{id}/events",
		"POST /v1/sessions/{id}/cancel",
		"POST /v1/approvals/{id}",
	} {
		allow.Handle(p, fwd)
	}
	allow.HandleFunc("POST /v1/sessions/{id}/prompt", eb.panelPrompt)
	mux.HandleFunc("/panel/hub/{path...}", eb.panelAuth(func(w http.ResponseWriter, r *http.Request) {
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/v1/" + r.PathValue("path")
		r2.URL.RawPath = ""
		allow.ServeHTTP(w, r2)
	}))
	mux.HandleFunc("GET /panel/options", eb.panelAuth(eb.handlePanelOptions))
	mux.HandleFunc("POST /panel/new", eb.panelAuth(eb.handlePanelNew))
	mux.HandleFunc("GET /panel/driver", eb.panelAuth(eb.handlePanelDriver))

	// The CDP endpoint of one session's browser tools: the same as the
	// unprefixed one, with the session noted on each command it sends.
	scoped := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			h(w, r.WithContext(withSession(r.Context(), r.PathValue("sid"))))
		}
	}
	mux.HandleFunc("GET /s/{sid}/json/version", scoped(eb.handleVersion))
	mux.HandleFunc("GET /s/{sid}/json/version/", scoped(eb.handleVersion))
	mux.HandleFunc("GET /s/{sid}/json/list", scoped(eb.handleList))
	mux.HandleFunc("GET /s/{sid}/json/list/", scoped(eb.handleList))
	mux.HandleFunc("GET /s/{sid}/json", scoped(eb.handleList))
	mux.HandleFunc("PUT /s/{sid}/json/new", scoped(eb.handleNewTab))
	mux.HandleFunc("GET /s/{sid}/json/activate/{id}", scoped(eb.handleActivate))
	mux.HandleFunc("GET /s/{sid}/devtools/page/{id}", scoped(eb.handlePageWS))
	mux.HandleFunc("GET /s/{sid}/devtools/browser/ext", scoped(eb.handleBrowserWS))
	mux.HandleFunc("POST /s/{sid}/reset", scoped(eb.handleReset))
}

type sessionKey struct{}

func withSession(ctx context.Context, sid string) context.Context {
	return context.WithValue(ctx, sessionKey{}, sid)
}

func sessionOf(ctx context.Context) string {
	s, _ := ctx.Value(sessionKey{}).(string)
	return s
}

// wsPrefix is the path before /devtools/ in the WebSocket URLs a request
// is told: its session's, when it came in under /s/<session>.
func wsPrefix(ctx context.Context) string {
	if s := sessionOf(ctx); s != "" {
		return "/s/" + s
	}
	return ""
}

// setupMethod reports whether a CDP method is one a client sends on
// attaching to every tab, not because it works on that one.
func setupMethod(m string) bool {
	if strings.HasSuffix(m, ".enable") || strings.HasSuffix(m, ".disable") {
		return true
	}
	for _, p := range []string{"Target.", "Browser.", "Emulation.", "Log.", "Fetch.", "Inspector.", "Performance.", "Security."} {
		if strings.HasPrefix(m, p) {
			return true
		}
	}
	switch m {
	case "Page.getFrameTree", "Page.setLifecycleEventsEnabled", "Page.addScriptToEvaluateOnNewDocument",
		"Page.createIsolatedWorld", "Page.setInterceptFileChooserDialog", "Page.setBypassCSP",
		"Runtime.runIfWaitingForDebugger", "Runtime.addBinding", "Network.setCacheDisabled",
		"Network.setExtraHTTPHeaders", "Network.setBypassServiceWorker", "Page.setDownloadBehavior":
		return true
	}
	return false
}

// noteDriver records that the session of ctx (if any) drove tabID.
func (eb *ExtBridge) noteDriver(ctx context.Context, tabID, method string) {
	sid := sessionOf(ctx)
	if sid == "" || tabID == "" || setupMethod(method) {
		return
	}
	eb.panel.mu.Lock()
	if eb.panel.drivers == nil {
		eb.panel.drivers = map[string]driverMark{}
	}
	eb.panel.drivers[tabID] = driverMark{Session: sid, Method: method, At: time.Now()}
	eb.panel.mu.Unlock()
}

func (eb *ExtBridge) forgetDriver(tabID string) {
	eb.panel.mu.Lock()
	delete(eb.panel.drivers, tabID)
	eb.panel.mu.Unlock()
}

// Driver is the session that drove tab last, if it did within driverFresh
// and the tab is in the Paddock group.
func (eb *ExtBridge) Driver(tab string) (driverMark, bool) {
	eb.mu.Lock()
	in := slices.ContainsFunc(eb.tabs, func(t TabInfo) bool { return t.ID == tab })
	eb.mu.Unlock()
	eb.panel.mu.Lock()
	d, ok := eb.panel.drivers[tab]
	eb.panel.mu.Unlock()
	if !ok || !in || time.Since(d.At) > driverFresh {
		return driverMark{}, false
	}
	return d, true
}

func (eb *ExtBridge) handlePanelDriver(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"stopped": eb.b.Stopped()}
	if d, ok := eb.Driver(r.URL.Query().Get("tab")); ok {
		out["session"], out["method"], out["at"] = d.Session, d.Method, d.At
	}
	writeJSON(w, http.StatusOK, out)
}

// forwardHub serves an allowed request with the Hub's API in process, as
// the Hub's own app on this machine would ask it.
func (eb *ExtBridge) forwardHub(w http.ResponseWriter, r *http.Request) {
	hub, _ := eb.hubHandler()
	if hub == nil {
		http.Error(w, "the Paddock Hub is not attached to this bridge", http.StatusServiceUnavailable)
		return
	}
	r.Header.Del("Origin")
	r.Header.Del(panelTokenHeader)
	r.Host = "127.0.0.1"
	r.RequestURI = ""
	hub.ServeHTTP(w, r)
}

// hubDo asks the Hub's API in process and keeps its whole answer.
func (eb *ExtBridge) hubDo(ctx context.Context, method, path string, body []byte) (*httptest.ResponseRecorder, error) {
	hub, _ := eb.hubHandler()
	if hub == nil {
		return nil, errors.New("the Paddock Hub is not attached to this bridge")
	}
	req := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1"+path, bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:1"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	hub.ServeHTTP(rec, req)
	return rec, nil
}

// panelPrompt sends the person's message as the app does: a conversation
// in terminal mode is switched back to the conversation, a stopped one is
// resumed (there is no Resume button: a message resumes it), then the
// message goes. The Hub's answer to the last try is the panel's.
func (eb *ExtBridge) panelPrompt(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	base := "/v1/sessions/" + url.PathEscape(r.PathValue("id"))
	rec, err := eb.hubDo(ctx, http.MethodPost, base+"/prompt", body)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	for range 2 { // terminal mode, then stopped: each is fixed once
		if rec.Code/100 == 2 {
			break
		}
		var fix *httptest.ResponseRecorder
		switch msg := rec.Body.String(); {
		case strings.Contains(msg, "is in terminal mode"):
			fix, err = eb.hubDo(ctx, http.MethodPost, base+"/view", []byte(`{"view":"conversation"}`))
		case strings.Contains(msg, "is not running; resume it first"):
			fix, err = eb.hubDo(ctx, http.MethodPost, base+"/resume", nil)
		}
		if fix == nil || err != nil {
			break
		}
		if fix.Code/100 != 2 {
			rec = fix // why it could not come back
			break
		}
		if rec, err = eb.hubDo(ctx, http.MethodPost, base+"/prompt", body); err != nil {
			writeErr(w, http.StatusServiceUnavailable, err)
			return
		}
	}
	for k, v := range rec.Header() {
		w.Header()[k] = v
	}
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

// hubCall asks the Hub's API in process; out decodes a 2xx answer.
func (eb *ExtBridge) hubCall(ctx context.Context, method, path string, body any, out any) error {
	hub, _ := eb.hubHandler()
	if hub == nil {
		return errors.New("the Paddock Hub is not attached to this bridge")
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1"+path, rd)
	req.RemoteAddr = "127.0.0.1:1"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	hub.ServeHTTP(rec, req)
	if rec.Code/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return errors.New(strings.TrimSpace(rec.Body.String()))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(rec.Body.Bytes(), out)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

// ---- ＋新建 ----

// PanelModel is a model the panel offers for a program.
type PanelModel struct {
	ID   string `json:"id"`
	Pool bool   `json:"pool,omitempty"` // the quota pool's, not the program's own
}

// PanelProgram is an installed agent program and the models it runs.
type PanelProgram struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Icon   string       `json:"icon,omitempty"`
	Model  string       `json:"model,omitempty"` // its default model ("" its own default)
	Device string       `json:"-"`
	Models []PanelModel `json:"models"`
}

// PanelProject is a project a conversation can start in.
type PanelProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// PanelOptions are the ＋新建 menu's choices, as the app's menu has them
// (app/nui/newmenu: Projects, Installed, firstProgram, client.RunnableModels).
type PanelOptions struct {
	Projects []PanelProject `json:"projects"`
	Programs []PanelProgram `json:"programs"`
	Program  string         `json:"program,omitempty"` // the one picked with none chosen
}

// preferredPrograms is the order a new agent's program is picked in.
var preferredPrograms = []string{"claude", "codex", "antigravity", "opencode", "kimi"}

type hubAgent struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Icon        string            `json:"icon"`
	Installed   bool              `json:"installed"`
	GatewayOnly bool              `json:"gateway_only"`
	Defaults    *agentcfg.Default `json:"defaults"`
	Reported    *struct {
		Models []struct {
			Value string `json:"value"`
		} `json:"models"`
	} `json:"reported"`
}

type hubSnapshot struct {
	Projects []struct{ ID, Name, Repo string } `json:"projects"`
}

// gatewayModels are the quota pool's model ids, its groups first.
func gatewayModels(ctx context.Context, base string) []string {
	if base == "" {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, strings.TrimRight(base, "/")+"/v1/models", nil)
	if err != nil {
		return nil
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out) != nil {
		return nil
	}
	var groups, ids []string
	for _, m := range out.Data {
		if m.ID == "" {
			continue
		}
		if strings.HasPrefix(m.ID, "group/") {
			groups = append(groups, m.ID)
		} else {
			ids = append(ids, m.ID)
		}
	}
	sort.Strings(ids)
	return append(groups, ids...)
}

// panelOptions builds the ＋新建 choices from the Hub's agents, its
// projects and the pool's models.
func panelOptions(agents []hubAgent, snap hubSnapshot, pool []string) PanelOptions {
	opts := PanelOptions{Projects: []PanelProject{}, Programs: []PanelProgram{}}
	for _, p := range snap.Projects {
		if p.Repo != "" {
			opts.Projects = append(opts.Projects, PanelProject{ID: p.ID, Name: p.Name, Path: p.Repo})
		}
	}
	seen := map[string]bool{}
	for _, a := range agents {
		if !a.Installed || a.GatewayOnly || seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		var d agentcfg.Default
		if a.Defaults != nil {
			d = *a.Defaults
		}
		pr := PanelProgram{ID: a.ID, Name: a.Name, Icon: a.Icon, Model: d.Model, Device: d.Device, Models: []PanelModel{}}
		have := map[string]bool{}
		add := func(id string, pooled bool) {
			if id != "" && !have[id] {
				have[id] = true
				pr.Models = append(pr.Models, PanelModel{ID: id, Pool: pooled})
			}
		}
		if a.Reported != nil {
			for _, m := range a.Reported.Models {
				add(m.Value, false)
			}
		}
		if len(pr.Models) == 0 && a.ID == "claude" {
			for _, id := range claudeauth.DefaultModels {
				add(id, false)
			}
		}
		switch {
		case agentcfg.TakesPoolModels(a.ID):
			for _, id := range pool {
				add(id, true)
			}
		case !d.Direct && slices.Contains(pool, d.Model):
			add(d.Model, true)
		}
		opts.Programs = append(opts.Programs, pr)
	}
	for _, id := range preferredPrograms {
		if seen[id] {
			opts.Program = id
			break
		}
	}
	if opts.Program == "" && len(opts.Programs) > 0 {
		opts.Program = opts.Programs[0].ID
	}
	return opts
}

func (eb *ExtBridge) options(ctx context.Context) (PanelOptions, error) {
	var agents []hubAgent
	if err := eb.hubCall(ctx, http.MethodGet, "/v1/agents", nil, &agents); err != nil {
		return PanelOptions{}, err
	}
	var snap hubSnapshot
	if err := eb.hubCall(ctx, http.MethodGet, "/v1/snapshot", nil, &snap); err != nil {
		return PanelOptions{}, err
	}
	_, gw := eb.hubHandler()
	return panelOptions(agents, snap, gatewayModels(ctx, gw)), nil
}

func (eb *ExtBridge) handlePanelOptions(w http.ResponseWriter, r *http.Request) {
	opts, err := eb.options(r.Context())
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, opts)
}

// PanelPage is the tab a new conversation is started from.
type PanelPage struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Selection string `json:"selection,omitempty"`
}

// PanelNew is the side panel's ＋新建.
type PanelNew struct {
	Project string     `json:"project"` // a project's path (PanelProject.Path)
	Program string     `json:"program"`
	Model   string     `json:"model,omitempty"`
	Prompt  string     `json:"prompt"`
	Page    *PanelPage `json:"page,omitempty"`
	Lang    string     `json:"lang,omitempty"`
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8Start(s[n]) {
		n--
	}
	return s[:n] + "…"
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// pageBlock is the page as the new conversation's first message carries
// it, at most pageContextMax bytes.
func pageBlock(p *PanelPage, zh bool) string {
	if p == nil || (strings.TrimSpace(p.URL) == "" && strings.TrimSpace(p.Title) == "") {
		return ""
	}
	var b strings.Builder
	if zh {
		b.WriteString("当前页面（从 Chrome 侧边栏附上）：\n")
	} else {
		b.WriteString("Current page (attached from the Chrome side panel):\n")
	}
	if t := clip(p.Title, 300); t != "" {
		b.WriteString("- " + t + "\n")
	}
	if u := clip(p.URL, 2000); u != "" {
		b.WriteString("- " + u + "\n")
	}
	if sel := strings.TrimSpace(p.Selection); sel != "" {
		room := pageContextMax - b.Len() - 40
		if room > 0 {
			if zh {
				b.WriteString("选中的文字：\n")
			} else {
				b.WriteString("Selected text:\n")
			}
			for _, line := range strings.Split(clip(sel, room), "\n") {
				b.WriteString("> " + line + "\n")
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func firstLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return clip(s, n)
}

// teamRequest is the Hub's POST /v1/teams for a PanelNew already checked
// against the options.
func teamRequest(in PanelNew, prog PanelProgram) map[string]any {
	zh := !strings.HasPrefix(strings.ToLower(in.Lang), "en")
	desc := strings.TrimSpace(in.Prompt)
	if blk := pageBlock(in.Page, zh); blk != "" {
		desc += "\n\n" + blk
	}
	lead := map[string]any{"agent": prog.ID, "role": "lead"}
	if in.Model != "" {
		lead["model"] = in.Model
	}
	if prog.Device != "" {
		lead["device"] = prog.Device
	}
	lang := "zh"
	if !zh {
		lang = "en"
	}
	yes := true
	title := firstLine(in.Prompt, 60)
	if title == "" && in.Page != nil {
		title = firstLine(in.Page.Title, 60) // "": the Hub names it after the project
	}
	return map[string]any{
		"title":        title,
		"description":  desc,
		"dir":          in.Project,
		"template":     "single",
		"lead":         lead,
		"worktree":     &yes,
		"auto_approve": false,
		"lang":         lang,
	}
}

func (eb *ExtBridge) handlePanelNew(w http.ResponseWriter, r *http.Request) {
	var in PanelNew
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// The prompt is optional, as in the app's New conversation: with none
	// (and no page attached) the agent waits for the first message.
	opts, err := eb.options(r.Context())
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	if !slices.ContainsFunc(opts.Projects, func(p PanelProject) bool { return p.Path == in.Project }) {
		writeErr(w, http.StatusBadRequest, errors.New("choose one of the projects"))
		return
	}
	i := slices.IndexFunc(opts.Programs, func(p PanelProgram) bool { return p.ID == in.Program })
	if i < 0 {
		writeErr(w, http.StatusBadRequest, errors.New("choose one of the installed agent programs"))
		return
	}
	prog := opts.Programs[i]
	if in.Model != "" && !slices.ContainsFunc(prog.Models, func(m PanelModel) bool { return m.ID == in.Model }) {
		writeErr(w, http.StatusBadRequest, errors.New("choose one of the program's models"))
		return
	}
	var ts struct {
		ID   string `json:"id"`
		Lead string `json:"lead"`
	}
	if err := eb.hubCall(context.WithoutCancel(r.Context()), http.MethodPost, "/v1/teams", teamRequest(in, prog), &ts); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if ts.Lead == "" {
		writeErr(w, http.StatusBadGateway, errors.New("the Hub did not start the agent"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"session": ts.Lead, "team": ts.ID})
}
