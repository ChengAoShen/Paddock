package browser

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// ExtBridge is a loopback-only HTTP + WebSocket bridge that turns the Chrome
// MV3 Paddock extension's chrome.debugger channel into a standard CDP endpoint
// (/json/version, /json/list, /json/new, /devtools/page/{id}, /devtools/browser/ext).
//
// Invariants:
//   - Listens strictly on 127.0.0.1.
//   - /ext/ws requires a constant-time match on the per-home pairing token AND
//     rejects any non-extension browser Origin (blocks CSWSH from web pages).
//   - Only tabs inside the extension's "Paddock" tab group are exposed.
type ExtBridge struct {
	b      *Browser
	ln     net.Listener
	srv    *http.Server
	addr   string
	tok    string
	ctx    context.Context
	cancel context.CancelFunc

	mu         sync.Mutex
	extWriteMu sync.Mutex
	extConn    *websocket.Conn
	tabs       []TabInfo
	stopped    bool
	pending    map[string]chan extMsg
	subs       map[string]map[chan extMsg]struct{} // tabID (or "*" for browser) -> subscribers
	reqSeq     atomic.Int64
	closed     bool
	panel      panelState    // the side panel's Hub and who drives which tab (extpanel.go)
	lastDemand time.Time     // the agents' last command (extwake.go)
	wantUntil  time.Time     // an agent's tool call waits for the extension until then
	connCh     chan struct{} // closed when the extension connects (GET /ext/want waits on it)
	checkins   atomic.Int64  // GET /ext/checkin answered
	now        func() time.Time
	demand     chan struct{} // wakes keepAlive
	lastHeard  time.Time     // the extension's last check-in or socket (extwake.go)
	pingEvery  time.Duration // extPingEvery and extKeepFor when started
	keepFor    time.Duration
	held       map[string]int // tabID -> browser connections that attached it (release)
}

type extMsg struct {
	Type  string `json:"type"`
	ReqID string `json:"reqId,omitempty"`
	TabID string `json:"tabId,omitempty"`
	// Session is a child session of the tab's debugger (an out-of-process
	// iframe, a worker): a command goes to it, an event came from it.
	Session string          `json:"sessionId,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	URL     string          `json:"url,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   string          `json:"error,omitempty"`
	Tabs    []TabInfo       `json:"tabs,omitempty"`
	Tab     *TabInfo        `json:"tab,omitempty"`
	Stopped bool            `json:"stopped,omitempty"`
	OK      bool            `json:"ok,omitempty"`
	X       float64         `json:"x,omitempty"`
	Y       float64         `json:"y,omitempty"`
}

// StartExtBridge listens on 127.0.0.1:<port> (port 0 chooses an ephemeral port).
func StartExtBridge(b *Browser, port int) (*ExtBridge, error) {
	tok, err := b.ExtToken()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, err
	}
	bctx, bcancel := context.WithCancel(context.Background())
	eb := &ExtBridge{
		b:         b,
		ln:        ln,
		addr:      ln.Addr().String(),
		tok:       tok,
		ctx:       bctx,
		cancel:    bcancel,
		pending:   map[string]chan extMsg{},
		subs:      map[string]map[chan extMsg]struct{}{},
		demand:    make(chan struct{}, 1),
		connCh:    make(chan struct{}),
		pingEvery: extPingEvery,
		keepFor:   extKeepFor,
	}
	eb.lastHeard = eb.clock()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ext/ws", eb.handleExtWS)
	mux.HandleFunc("POST /ext/pair", eb.handlePair)      // a store install's pairing (extpair.go)
	mux.HandleFunc("GET /ext/checkin", eb.handleCheckin) // the extension's alarm (extwake.go)
	mux.HandleFunc("GET /ext/state", eb.handleState)     // is it there (extwake.go)
	mux.HandleFunc("GET /ext/want", eb.handleWant)       // an agent's tool call waits for it
	mux.HandleFunc("GET /json/version", eb.handleVersion)
	mux.HandleFunc("GET /json/list", eb.handleList)
	mux.HandleFunc("GET /json/version/{$}", eb.handleVersion)
	mux.HandleFunc("GET /json", eb.handleList)
	mux.HandleFunc("GET /json/{$}", eb.handleList)
	mux.HandleFunc("GET /json/list/{$}", eb.handleList)
	mux.HandleFunc("PUT /json/new", eb.handleNewTab)
	mux.HandleFunc("GET /json/new", eb.handleNewTab)
	mux.HandleFunc("GET /json/activate/{id}", eb.handleActivate)
	mux.HandleFunc("GET /devtools/page/{id}", eb.handlePageWS)
	mux.HandleFunc("GET /devtools/browser/ext", eb.handleBrowserWS)
	eb.panelRoutes(mux)
	eb.srv = &http.Server{Handler: guard(mux)}
	go func() { _ = eb.srv.Serve(ln) }()
	return eb, nil
}

// Addr returns the listening host:port ("127.0.0.1:<port>").
func (eb *ExtBridge) Addr() string { return eb.addr }

// Endpoint returns the HTTP CDP base URL ("http://127.0.0.1:<port>").
func (eb *ExtBridge) Endpoint() string { return "http://" + eb.addr }

// ExtWSURL returns the WebSocket URL for the Chrome extension.
func (eb *ExtBridge) ExtWSURL() string { return "ws://" + eb.addr + "/ext/ws" }

// Connected reports whether the Chrome extension is currently connected.
func (eb *ExtBridge) Connected() bool {
	eb.mu.Lock()
	defer eb.mu.Unlock()
	return eb.extConn != nil
}

// TabCount reports how many tabs are currently in the extension's Paddock group.
func (eb *ExtBridge) TabCount() int {
	eb.mu.Lock()
	defer eb.mu.Unlock()
	return len(eb.tabs)
}

// Close shuts down the bridge and drops all active connections.
func (eb *ExtBridge) Close() {
	eb.mu.Lock()
	if eb.closed {
		eb.mu.Unlock()
		return
	}
	eb.closed = true
	conn := eb.extConn
	eb.extConn = nil
	eb.mu.Unlock()
	eb.cancel()
	if conn != nil {
		_ = conn.CloseNow()
	}
	_ = eb.srv.Close()
	_ = eb.ln.Close()
}

// NotifyStop informs the connected extension to detach debuggers and turn the
// Paddock tab group grey. Asleep, it is told when it connects (the Hub's
// Stop is on disk: Browser.Stopped).
func (eb *ExtBridge) NotifyStop() {
	eb.b.setResumePending(false)
	_ = eb.sendExt(context.Background(), extMsg{Type: "stop"})
}

// NotifyResume informs the connected extension that control has resumed.
// Asleep, it is told when it connects next: its check-in says there is
// work until then.
func (eb *ExtBridge) NotifyResume() {
	if eb.sendExt(context.Background(), extMsg{Type: "resume"}) != nil {
		eb.b.setResumePending(true)
		return
	}
	eb.b.setResumePending(false)
}

// NotifyRipple asks the extension to render a click ripple on tabID.
func (eb *ExtBridge) NotifyRipple(tabID string, x, y float64) {
	_ = eb.sendExt(context.Background(), extMsg{Type: "ripple", TabID: tabID, X: x, Y: y})
}

func validExtOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	return strings.HasPrefix(origin, "chrome-extension://")
}

func (eb *ExtBridge) handleExtWS(w http.ResponseWriter, r *http.Request) {
	if !validExtOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	gotTok := r.URL.Query().Get("token")
	if subtle.ConstantTimeCompare([]byte(gotTok), []byte(eb.tok)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	conn.SetReadLimit(32 << 20)

	// Recorded before the connection shows as up: whoever sees it
	// connected finds it paired.
	eb.b.markExtSeen()
	eb.heard()
	eb.mu.Lock()
	prev := eb.extConn
	eb.extConn = conn
	close(eb.connCh)
	eb.connCh = make(chan struct{})
	eb.wantUntil = time.Time{} // the agent that waited has it now
	eb.mu.Unlock()
	if prev != nil {
		_ = prev.CloseNow()
	}
	// What the Hub wants of it, said while it slept: a Stop, or a Resume.
	switch {
	case eb.b.Stopped():
		eb.NotifyStop()
	case eb.b.resumePending():
		eb.NotifyResume()
	}
	// Pings only while agents drive it: otherwise its worker sleeps
	// (extwake.go).
	go eb.keepAlive(r.Context())

	defer func() {
		eb.mu.Lock()
		if eb.extConn == conn {
			eb.extConn, eb.lastHeard = nil, eb.clock()
			eb.tabs = nil
			for id, ch := range eb.pending {
				close(ch)
				delete(eb.pending, id)
			}
		}
		eb.mu.Unlock()
		_ = conn.CloseNow()
	}()

	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		var msg extMsg
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		eb.onExtMsg(r.Context(), msg)
	}
}

func (eb *ExtBridge) onExtMsg(ctx context.Context, msg extMsg) {
	switch msg.Type {
	case "ping":
		_ = eb.sendExt(ctx, extMsg{Type: "pong"})
	case "tabs":
		eb.mu.Lock()
		eb.tabs = append([]TabInfo(nil), msg.Tabs...)
		eb.stopped = msg.Stopped
		eb.mu.Unlock()
	case "user_stopped":
		eb.mu.Lock()
		eb.stopped = true
		eb.mu.Unlock()
		_ = eb.b.Stop(ctx)
	case "user_resumed":
		eb.mu.Lock()
		eb.stopped = false
		eb.mu.Unlock()
		_ = eb.b.Resume(ctx)
	case "cdp_event", "tab_created", "tab_removed":
		if msg.Type == "tab_removed" {
			eb.forgetDriver(msg.TabID)
		}
		eb.broadcastEvent(msg)
	default:
		if msg.ReqID != "" {
			eb.mu.Lock()
			ch := eb.pending[msg.ReqID]
			delete(eb.pending, msg.ReqID)
			eb.mu.Unlock()
			if ch != nil {
				ch <- msg
			}
		}
	}
}

func (eb *ExtBridge) sendExt(ctx context.Context, msg extMsg) error {
	eb.mu.Lock()
	conn := eb.extConn
	eb.mu.Unlock()
	if conn == nil {
		return errors.New("chrome extension is not connected")
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	eb.extWriteMu.Lock()
	defer eb.extWriteMu.Unlock()
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(wctx, websocket.MessageText, data)
}

func (eb *ExtBridge) callExt(ctx context.Context, msg extMsg) (extMsg, error) {
	id := strconv.FormatInt(eb.reqSeq.Add(1), 10)
	msg.ReqID = id
	ch := make(chan extMsg, 1)
	eb.mu.Lock()
	if eb.extConn == nil {
		eb.mu.Unlock()
		return extMsg{}, errors.New("chrome extension is not connected")
	}
	eb.pending[id] = ch
	eb.mu.Unlock()
	if isDemand(msg.Type) {
		eb.noteDemand()
	}

	if err := eb.sendExt(ctx, msg); err != nil {
		eb.mu.Lock()
		delete(eb.pending, id)
		eb.mu.Unlock()
		return extMsg{}, err
	}
	select {
	case <-ctx.Done():
		eb.mu.Lock()
		delete(eb.pending, id)
		eb.mu.Unlock()
		return extMsg{}, ctx.Err()
	case res, ok := <-ch:
		if !ok {
			return extMsg{}, errors.New("chrome extension disconnected")
		}
		switch {
		case msg.Type == "cdp" && res.Error == "":
			eb.noteDriver(ctx, msg.TabID, msg.Method)
		case msg.Type == "new_tab" && res.Tab != nil:
			eb.noteDriver(ctx, res.Tab.ID, "new_tab")
		}
		return res, nil
	}
}

func (eb *ExtBridge) subscribe(tabID string) (chan extMsg, func()) {
	ch := make(chan extMsg, 64)
	eb.mu.Lock()
	if eb.subs[tabID] == nil {
		eb.subs[tabID] = map[chan extMsg]struct{}{}
	}
	eb.subs[tabID][ch] = struct{}{}
	eb.mu.Unlock()
	return ch, func() {
		eb.mu.Lock()
		delete(eb.subs[tabID], ch)
		eb.mu.Unlock()
	}
}

func (eb *ExtBridge) broadcastEvent(msg extMsg) {
	eb.mu.Lock()
	targets := make([]chan extMsg, 0, len(eb.subs[msg.TabID])+len(eb.subs["*"]))
	for ch := range eb.subs[msg.TabID] {
		targets = append(targets, ch)
	}
	for ch := range eb.subs["*"] {
		targets = append(targets, ch)
	}
	eb.mu.Unlock()
	for _, ch := range targets {
		select {
		case ch <- msg:
		default:
		}
	}
}

func (eb *ExtBridge) handleVersion(w http.ResponseWriter, r *http.Request) {
	if !eb.Connected() {
		http.Error(w, "chrome extension not connected", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(Version{
		Browser:   "Chrome (Paddock Extension)",
		UserAgent: "PaddockExtensionBridge/1.0",
		WebSocket: "ws://" + r.Host + wsPrefix(r.Context()) + "/devtools/browser/ext",
	})
}

func (eb *ExtBridge) listTabs(ctx context.Context) ([]TabInfo, error) {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := eb.callExt(cctx, extMsg{Type: "list_tabs"})
	if err != nil {
		return nil, err
	}
	eb.mu.Lock()
	eb.tabs = append([]TabInfo(nil), res.Tabs...)
	eb.mu.Unlock()
	return res.Tabs, nil
}

func (eb *ExtBridge) handleList(w http.ResponseWriter, r *http.Request) {
	tabs, err := eb.listTabs(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	out := make([]Tab, 0, len(tabs))
	for _, t := range tabs {
		out = append(out, Tab{
			ID:        t.ID,
			Type:      "page",
			Title:     t.Title,
			URL:       t.URL,
			WebSocket: "ws://" + r.Host + wsPrefix(r.Context()) + "/devtools/page/" + url.PathEscape(t.ID),
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (eb *ExtBridge) handleNewTab(w http.ResponseWriter, r *http.Request) {
	targetURL := strings.TrimSpace(r.URL.RawQuery)
	if targetURL == "" {
		targetURL = "about:blank"
	} else if u, err := url.QueryUnescape(targetURL); err == nil {
		targetURL = u
	}
	cctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	res, err := eb.callExt(cctx, extMsg{Type: "new_tab", URL: targetURL})
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if res.Error != "" || res.Tab == nil {
		http.Error(w, res.Error, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(Tab{
		ID:        res.Tab.ID,
		Type:      "page",
		Title:     res.Tab.Title,
		URL:       res.Tab.URL,
		WebSocket: "ws://" + r.Host + wsPrefix(r.Context()) + "/devtools/page/" + url.PathEscape(res.Tab.ID),
	})
}

func (eb *ExtBridge) handleActivate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	res, err := eb.callExt(cctx, extMsg{Type: "activate_tab", TabID: id})
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if res.Error != "" {
		http.Error(w, res.Error, http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("Target activated"))
}

func (eb *ExtBridge) handlePageWS(w http.ResponseWriter, r *http.Request) {
	tabID := r.PathValue("id")
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	conn.SetReadLimit(32 << 20)
	wsCtx, wsCancel := context.WithCancel(r.Context())
	defer wsCancel()
	go func() {
		select {
		case <-eb.ctx.Done():
			wsCancel()
			_ = conn.CloseNow()
		case <-wsCtx.Done():
		}
	}()

	var writeMu sync.Mutex
	writeJSON := func(v any) error {
		b, _ := json.Marshal(v)
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.Write(wsCtx, websocket.MessageText, b)
	}

	evCh, unsub := eb.subscribe(tabID)
	defer unsub()
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case ev := <-evCh:
				if ev.Type != "cdp_event" {
					continue
				}
				_ = writeJSON(map[string]any{"method": ev.Method, "params": ev.Params})
			}
		}
	}()

	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(data, &req) != nil || req.Method == "" {
			continue
		}
		if eb.b.Stopped() {
			_ = writeJSON(map[string]any{
				"id":    req.ID,
				"error": map[string]any{"code": -32000, "message": "Browser control was stopped by the user"},
			})
			continue
		}
		cctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		res, err := eb.callExt(cctx, extMsg{Type: "cdp", TabID: tabID, Method: req.Method, Params: req.Params})
		cancel()
		if err != nil {
			_ = writeJSON(map[string]any{"id": req.ID, "error": map[string]any{"code": -32000, "message": err.Error()}})
			continue
		}
		if res.Error != "" {
			_ = writeJSON(map[string]any{"id": req.ID, "error": map[string]any{"code": -32000, "message": res.Error}})
			continue
		}
		result := res.Result
		if len(result) == 0 {
			result = json.RawMessage(`{}`)
		}
		_ = writeJSON(map[string]any{"id": req.ID, "result": result})
	}
}

// extContextID is the browser context the bridge says the Paddock group's
// tabs are in.
const extContextID = "paddock-ext"

// targetOf is the id a CDP client knows tab t by: its CDP target id, or
// Chrome's tab id from an extension too old to report one.
func targetOf(t TabInfo) string {
	if t.Target != "" {
		return t.Target
	}
	return t.ID
}

// hold notes that a browser connection attached tabID.
func (eb *ExtBridge) hold(tabID string) {
	eb.mu.Lock()
	if eb.held == nil {
		eb.held = map[string]int{}
	}
	eb.held[tabID]++
	eb.mu.Unlock()
}

// release ends a browser connection's hold on tabID; the last one asks the
// extension to detach its debugger. The debugger outlives a CDP client (it
// is the extension's), and one left attached keeps the domains the client
// enabled: the next client's Runtime.enable would report no contexts, and
// Playwright would wait for them for ever.
func (eb *ExtBridge) release(tabID string) {
	eb.mu.Lock()
	eb.held[tabID]--
	last := eb.held[tabID] <= 0
	if last {
		delete(eb.held, tabID)
	}
	eb.mu.Unlock()
	if last {
		_ = eb.sendExt(context.Background(), extMsg{Type: "detach", TabID: tabID})
	}
}

// handleBrowserWS is the browser-level CDP endpoint Playwright connects to
// (connectOverCDP). It names each tab of the Paddock group by its CDP target
// id, as Chrome does, and gives each a flattened session; the extension
// is asked by Chrome's tab id. A tab's child sessions (out-of-process
// iframes, workers its debugger attaches to) pass through by their own ids.
func (eb *ExtBridge) handleBrowserWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
	conn.SetReadLimit(32 << 20)
	wsCtx, wsCancel := context.WithCancel(r.Context())
	defer wsCancel()
	go func() {
		select {
		case <-eb.ctx.Done():
			wsCancel()
			_ = conn.CloseNow()
		case <-wsCtx.Done():
		}
	}()

	var writeMu sync.Mutex
	writeJSON := func(v any) error {
		b, _ := json.Marshal(v)
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.Write(wsCtx, websocket.MessageText, b)
	}

	var sessMu sync.Mutex
	sessions := map[string]string{}    // sessionId -> tabID
	tabSessions := map[string]string{} // tabID -> primary auto-attached sessionId
	children := map[string]string{}    // child sessionId -> tabID
	known := map[string]TabInfo{}      // tabID -> what the extension last said of it
	var discover, autoAttach bool
	var sessSeq atomic.Int64

	learn := func(tabs ...TabInfo) {
		sessMu.Lock()
		for _, t := range tabs {
			if t.ID != "" {
				known[t.ID] = t
			}
		}
		sessMu.Unlock()
	}
	listTabs := func() ([]TabInfo, error) {
		tabs, err := eb.listTabs(r.Context())
		learn(tabs...)
		return tabs, err
	}
	find := func(target string) (TabInfo, bool) {
		sessMu.Lock()
		defer sessMu.Unlock()
		for _, t := range known {
			if targetOf(t) == target {
				return t, true
			}
		}
		return TabInfo{}, false
	}
	// tabOf is the tab a client's target id names: one the bridge has
	// heard of, else one the extension lists now, else the id itself (an
	// older extension's tab id; a tab outside the group, which it refuses).
	tabOf := func(target string) TabInfo {
		if t, ok := find(target); ok {
			return t
		}
		if _, err := listTabs(); err == nil {
			if t, ok := find(target); ok {
				return t
			}
		}
		return TabInfo{ID: target, Target: target}
	}

	// Every tab is said to be in one browser context: Playwright detaches
	// from a target that names none, and takes a context it does not know
	// for its default one.
	targetInfo := func(t TabInfo, attached bool) map[string]any {
		return map[string]any{
			"targetId":         targetOf(t),
			"browserContextId": extContextID,
			"type":             "page",
			"title":            t.Title,
			"url":              t.URL,
			"attached":         attached,
			"canAccessOpener":  false,
		}
	}

	attachTab := func(t TabInfo) string {
		sessMu.Lock()
		if existing := tabSessions[t.ID]; existing != "" {
			sessMu.Unlock()
			return existing
		}
		sid := fmt.Sprintf("paddock-sess-%d", sessSeq.Add(1))
		sessions[sid] = t.ID
		tabSessions[t.ID] = sid
		sessMu.Unlock()
		eb.hold(t.ID)
		_ = writeJSON(map[string]any{
			"method": "Target.attachedToTarget",
			"params": map[string]any{
				"sessionId":          sid,
				"targetInfo":         targetInfo(t, true),
				"waitingForDebugger": false,
			},
		})
		return sid
	}

	errReply := func(id json.RawMessage, sid, msg string) {
		m := map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": msg}}
		if sid != "" {
			m["sessionId"] = sid
		}
		_ = writeJSON(m)
	}
	const stoppedMsg = "Browser control was stopped by the user"

	defer func() {
		sessMu.Lock()
		tabs := make([]string, 0, len(tabSessions))
		for tid := range tabSessions {
			tabs = append(tabs, tid)
		}
		clear(tabSessions)
		sessMu.Unlock()
		for _, tid := range tabs {
			eb.release(tid)
		}
	}()

	evCh, unsub := eb.subscribe("*")
	defer unsub()
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case ev := <-evCh:
				switch ev.Type {
				case "cdp_event":
					// A child session's coming and going, said on its
					// parent's: the bridge routes its commands by it.
					var child struct {
						SessionID string `json:"sessionId"`
					}
					if ev.Method == "Target.attachedToTarget" || ev.Method == "Target.detachedFromTarget" {
						_ = json.Unmarshal(ev.Params, &child)
					}
					sessMu.Lock()
					if child.SessionID != "" {
						if ev.Method == "Target.attachedToTarget" {
							children[child.SessionID] = ev.TabID
						} else {
							delete(children, child.SessionID)
						}
					}
					var to []string
					switch {
					case ev.Session != "":
						if children[ev.Session] == ev.TabID {
							to = append(to, ev.Session)
						}
					default:
						for sid, tid := range sessions {
							if tid == ev.TabID {
								to = append(to, sid)
							}
						}
					}
					sessMu.Unlock()
					for _, sid := range to {
						_ = writeJSON(map[string]any{"sessionId": sid, "method": ev.Method, "params": ev.Params})
					}
				case "tab_created":
					if ev.Tab == nil {
						continue
					}
					learn(*ev.Tab)
					sessMu.Lock()
					d, aa := discover, autoAttach
					already := tabSessions[ev.Tab.ID] != ""
					sessMu.Unlock()
					if d {
						_ = writeJSON(map[string]any{
							"method": "Target.targetCreated",
							"params": map[string]any{"targetInfo": targetInfo(*ev.Tab, already)},
						})
					}
					if aa && !already {
						attachTab(*ev.Tab)
					}
				case "tab_removed":
					if ev.TabID == "" {
						continue
					}
					sessMu.Lock()
					d := discover
					target := targetOf(TabInfo{ID: ev.TabID, Target: known[ev.TabID].Target})
					var detached []string
					for sid, tid := range sessions {
						if tid == ev.TabID {
							detached = append(detached, sid)
							delete(sessions, sid)
						}
					}
					for sid, tid := range children {
						if tid == ev.TabID {
							delete(children, sid)
						}
					}
					_, held := tabSessions[ev.TabID]
					delete(tabSessions, ev.TabID)
					delete(known, ev.TabID)
					sessMu.Unlock()
					if held {
						eb.release(ev.TabID)
					}
					for _, sid := range detached {
						_ = writeJSON(map[string]any{
							"method": "Target.detachedFromTarget",
							"params": map[string]any{"sessionId": sid, "targetId": target},
						})
					}
					if d {
						_ = writeJSON(map[string]any{
							"method": "Target.targetDestroyed",
							"params": map[string]any{"targetId": target},
						})
					}
				}
			}
		}
	}()

	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		var req struct {
			ID        json.RawMessage `json:"id"`
			SessionID string          `json:"sessionId"`
			Method    string          `json:"method"`
			Params    json.RawMessage `json:"params"`
		}
		if json.Unmarshal(data, &req) != nil || req.Method == "" {
			continue
		}

		// Session-scoped command -> forward to that tab in the Paddock group
		// (or to the child session of its debugger it names).
		if req.SessionID != "" {
			sessMu.Lock()
			tabID := sessions[req.SessionID]
			child := ""
			if tabID == "" {
				if tid := children[req.SessionID]; tid != "" {
					tabID, child = tid, req.SessionID
				}
			}
			sessMu.Unlock()
			if tabID == "" {
				errReply(req.ID, req.SessionID, "unknown sessionId")
				continue
			}
			// The tab's own debugger never waits (it attaches to a running
			// page); a child attached with waitForDebuggerOnStart does.
			if req.Method == "Runtime.runIfWaitingForDebugger" && child == "" {
				_ = writeJSON(map[string]any{"id": req.ID, "sessionId": req.SessionID, "result": map[string]any{}})
				continue
			}
			if eb.b.Stopped() {
				errReply(req.ID, req.SessionID, stoppedMsg)
				continue
			}
			cctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			res, err := eb.callExt(cctx, extMsg{Type: "cdp", TabID: tabID, Session: child, Method: req.Method, Params: req.Params})
			cancel()
			if err != nil || res.Error != "" {
				msg := res.Error
				if err != nil {
					msg = err.Error()
				}
				errReply(req.ID, req.SessionID, msg)
				continue
			}
			result := res.Result
			if len(result) == 0 {
				result = json.RawMessage(`{}`)
			}
			_ = writeJSON(map[string]any{"id": req.ID, "sessionId": req.SessionID, "result": result})
			continue
		}

		// Browser-level Target/Browser commands for Playwright connectOverCDP compatibility.
		switch req.Method {
		case "Browser.getVersion":
			_ = writeJSON(map[string]any{"id": req.ID, "result": map[string]any{
				"protocolVersion": "1.3",
				"product":         "Chrome (Paddock Extension)",
				"revision":        "paddock-ext-bridge",
				"userAgent":       "PaddockExtensionBridge/1.0",
				"jsVersion":       "V8",
			}})
		case "Target.getBrowserContexts":
			_ = writeJSON(map[string]any{"id": req.ID, "result": map[string]any{
				"browserContextIds": []string{},
			}})
		case "Target.setDiscoverTargets":
			var p struct {
				Discover bool `json:"discover"`
			}
			_ = json.Unmarshal(req.Params, &p)
			sessMu.Lock()
			discover = p.Discover
			sessMu.Unlock()
			if p.Discover {
				if tabs, err := listTabs(); err == nil {
					for _, t := range tabs {
						sessMu.Lock()
						att := tabSessions[t.ID] != ""
						sessMu.Unlock()
						_ = writeJSON(map[string]any{
							"method": "Target.targetCreated",
							"params": map[string]any{"targetInfo": targetInfo(t, att)},
						})
					}
				}
			}
			_ = writeJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
		case "Target.setAutoAttach":
			var p struct {
				AutoAttach bool `json:"autoAttach"`
				Flatten    bool `json:"flatten"`
			}
			_ = json.Unmarshal(req.Params, &p)
			sessMu.Lock()
			autoAttach = p.AutoAttach
			sessMu.Unlock()
			if p.AutoAttach {
				if tabs, err := listTabs(); err == nil {
					for _, t := range tabs {
						attachTab(t)
					}
				}
			}
			_ = writeJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
		case "Target.getTargets":
			tabs, err := listTabs()
			if err != nil {
				errReply(req.ID, "", err.Error())
				continue
			}
			infos := make([]map[string]any, 0, len(tabs))
			for _, t := range tabs {
				sessMu.Lock()
				att := tabSessions[t.ID] != ""
				sessMu.Unlock()
				infos = append(infos, targetInfo(t, att))
			}
			_ = writeJSON(map[string]any{"id": req.ID, "result": map[string]any{"targetInfos": infos}})
		case "Target.createTarget":
			if eb.b.Stopped() {
				errReply(req.ID, "", stoppedMsg)
				continue
			}
			var p struct {
				URL string `json:"url"`
			}
			_ = json.Unmarshal(req.Params, &p)
			cctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			res, err := eb.callExt(cctx, extMsg{Type: "new_tab", URL: p.URL})
			cancel()
			if err != nil || res.Error != "" || res.Tab == nil {
				msg := res.Error
				if err != nil {
					msg = err.Error()
				}
				errReply(req.ID, "", msg)
				continue
			}
			learn(*res.Tab)
			sessMu.Lock()
			d, aa := discover, autoAttach
			sessMu.Unlock()
			if d {
				_ = writeJSON(map[string]any{
					"method": "Target.targetCreated",
					"params": map[string]any{"targetInfo": targetInfo(*res.Tab, aa)},
				})
			}
			if aa {
				attachTab(*res.Tab)
			}
			_ = writeJSON(map[string]any{"id": req.ID, "result": map[string]any{"targetId": targetOf(*res.Tab)}})
		case "Target.attachToTarget":
			var p struct {
				TargetID string `json:"targetId"`
			}
			_ = json.Unmarshal(req.Params, &p)
			sid := attachTab(tabOf(p.TargetID))
			_ = writeJSON(map[string]any{"id": req.ID, "result": map[string]any{"sessionId": sid}})
		case "Target.detachFromTarget":
			var p struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(req.Params, &p)
			sessMu.Lock()
			tid := sessions[p.SessionID]
			delete(sessions, p.SessionID)
			held := tid != "" && tabSessions[tid] == p.SessionID
			if held {
				delete(tabSessions, tid)
			}
			target := targetOf(TabInfo{ID: tid, Target: known[tid].Target})
			sessMu.Unlock()
			if held {
				eb.release(tid)
			}
			if tid != "" {
				_ = writeJSON(map[string]any{
					"method": "Target.detachedFromTarget",
					"params": map[string]any{"sessionId": p.SessionID, "targetId": target},
				})
			}
			_ = writeJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
		case "Target.closeTarget", "Target.activateTarget":
			if eb.b.Stopped() {
				errReply(req.ID, "", stoppedMsg)
				continue
			}
			var p struct {
				TargetID string `json:"targetId"`
			}
			_ = json.Unmarshal(req.Params, &p)
			typ := "close_tab"
			if req.Method == "Target.activateTarget" {
				typ = "activate_tab"
			}
			cctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			res, err := eb.callExt(cctx, extMsg{Type: typ, TabID: tabOf(p.TargetID).ID})
			cancel()
			if err != nil || res.Error != "" {
				msg := res.Error
				if err != nil {
					msg = err.Error()
				}
				errReply(req.ID, "", msg)
				continue
			}
			if typ == "close_tab" {
				_ = writeJSON(map[string]any{"id": req.ID, "result": map[string]any{"success": true}})
			} else {
				_ = writeJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
			}
		default:
			_ = writeJSON(map[string]any{"id": req.ID, "result": map[string]any{}})
		}
	}
}
