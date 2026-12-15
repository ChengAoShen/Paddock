package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"
)

// termRoutes registers the terminal endpoints:
//
//	GET    /v1/sessions/{id}/terminals                  [TermInfo]
//	POST   /v1/sessions/{id}/terminals                  TermRequest -> TermInfo
//	GET    /v1/sessions/{id}/terminals/{name}/ws        attach (WebSocket; ?cols=&rows=&readonly=1&create=0)
//	POST   /v1/sessions/{id}/terminals/{name}/resize    {cols, rows}
//	DELETE /v1/sessions/{id}/terminals/{name}           kill
//	POST   /v1/sessions/{id}/view                       ViewRequest -> Meta (terminal / conversation mode)
//	GET    /v1/sessions/{id}/git                        GitInfo
//	GET    /v1/sessions/{id}/files?q=                   [path] the work tree's files matching q
//	POST   /v1/sessions/{id}/checkpoints               {message} -> SnapshotResult
//	POST   /v1/checkouts                                CloneRequest -> CloneResult (on this machine)
func (m *Manager) termRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/sessions/{id}/terminals", func(w http.ResponseWriter, r *http.Request) {
		list, err := m.Terminals(r.Context(), r.PathValue("id"))
		reply(w, list, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/terminals", func(w http.ResponseWriter, r *http.Request) {
		var req TermRequest
		if !decode(w, r, &req) {
			return
		}
		info, err := m.StartTerminal(r.Context(), r.PathValue("id"), req)
		reply(w, info, err)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/terminals/{name}/ws", m.serveTermWS)
	mux.HandleFunc("POST /v1/sessions/{id}/terminals/{name}/resize", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Cols int `json:"cols"`
			Rows int `json:"rows"`
		}
		if !decode(w, r, &req) {
			return
		}
		reply(w, ok, m.ResizeTerminal(r.Context(), r.PathValue("id"), r.PathValue("name"), req.Cols, req.Rows))
	})
	mux.HandleFunc("DELETE /v1/sessions/{id}/terminals/{name}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok, m.KillTerminal(r.Context(), r.PathValue("id"), r.PathValue("name")))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/view", func(w http.ResponseWriter, r *http.Request) {
		var req ViewRequest
		if !decode(w, r, &req) {
			return
		}
		meta, err := m.SetView(r.Context(), r.PathValue("id"), req)
		reply(w, meta, err)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/git", func(w http.ResponseWriter, r *http.Request) {
		g, err := m.Git(r.Context(), r.PathValue("id"))
		reply(w, g, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/worktree/inspect", func(w http.ResponseWriter, r *http.Request) {
		var req InspectWorktreeRequest
		if !decode(w, r, &req) {
			return
		}
		res, err := m.InspectWorktree(r.Context(), r.PathValue("id"), req)
		reply(w, res, err)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/files", func(w http.ResponseWriter, r *http.Request) {
		list, err := m.Files(r.Context(), r.PathValue("id"), r.URL.Query().Get("q"))
		if list == nil {
			list = []string{}
		}
		reply(w, list, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/checkpoints", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Message string `json:"message"`
		}
		if !decode(w, r, &req) {
			return
		}
		res, err := m.Snapshot(r.Context(), r.PathValue("id"), firstNonEmptyStr(req.Message, "snapshot"))
		reply(w, res, err)
	})
	mux.HandleFunc("POST /v1/checkouts", func(w http.ResponseWriter, r *http.Request) {
		var req CloneRequest
		if !decode(w, r, &req) {
			return
		}
		res, err := m.Clone(r.Context(), "", req)
		reply(w, res, err)
	})
}

func firstNonEmptyStr(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// serveTermWS attaches a WebSocket to a terminal (see termproto.go). The
// API's loopback Host and Origin checks have passed already, hence no
// origin check of the WebSocket's own.
func (m *Manager) serveTermWS(w http.ResponseWriter, r *http.Request) {
	o := termOpenFrom(r)
	if node, ok := strings.CutPrefix(o.Session, MachineTerm+"@"); ok && !IsLocalNode(node) {
		m.proxyMachineWS(w, r, o, node)
		return
	}
	if m.remote(o.Session) != nil {
		m.proxyTermWS(w, r, o)
		return
	}
	t, err := m.openTerm(r.Context(), o)
	if err != nil {
		reply(w, nil, err)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	ws.SetReadLimit(maxTermFrame)
	ServeTerm(r.Context(), t, WSMsgConn(ws), o)
}

// openTerm finds the terminal to attach, starting it when allowed.
func (m *Manager) openTerm(ctx context.Context, o TermOpen) (*Term, error) {
	if o.Name == "" {
		o.Name = TermAgent
	}
	t := m.term(o.Session, o.Name)
	if t != nil && (t.Running() || o.NoCreate || o.Readonly) {
		return t, nil // a finished one still shows its last output and exit
	}
	if o.NoCreate || o.Readonly {
		if _, err := m.Session(o.Session); err != nil {
			return nil, notFound(err)
		}
		return nil, notFound(fmt.Errorf("no terminal %s in session %s", o.Name, o.Session))
	}
	if _, err := m.StartTerminal(ctx, o.Session, TermRequest{Name: o.Name, Cols: o.Cols, Rows: o.Rows, SignIn: o.SignIn, Home: o.Home}); err != nil {
		return nil, err
	}
	if t = m.term(o.Session, o.Name); t == nil {
		return nil, errors.New("terminal ended at once")
	}
	return t, nil
}

// ServeTerm runs one viewer of t over mc until either side ends.
func ServeTerm(ctx context.Context, t *Term, mc TermMsgConn, o TermOpen) {
	defer mc.Close()
	v, replay := t.attach(o.Readonly)
	defer v.detach()
	if !o.Readonly && o.Cols > 0 && o.Rows > 0 {
		_ = t.Resize(o.Cols, o.Rows, v)
	}
	info := t.Info()
	if err := mc.WriteMsg(ctx, TermControl, termControl{T: "hello", Terminal: &info, Readonly: o.Readonly}.json()); err != nil {
		return
	}
	if len(replay) > 0 {
		if err := mc.WriteMsg(ctx, TermData, replay); err != nil {
			return
		}
	}
	if t.Running() {
		t.p.Redraw()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		defer cancel()
		for {
			kind, b, err := mc.ReadMsg(ctx)
			if err != nil {
				return
			}
			if o.Readonly {
				continue
			}
			if kind == TermData {
				if _, err := t.Write(b); err != nil {
					return
				}
				continue
			}
			var c termControl
			if json.Unmarshal(b, &c) == nil && c.T == "resize" {
				_ = t.Resize(c.Cols, c.Rows, v)
			}
		}
	}()
	for {
		select {
		case msg, ok := <-v.ch:
			if !ok {
				if t.Running() {
					_ = mc.WriteMsg(ctx, TermControl, termControl{T: "error", Message: "viewer too slow; reattach"}.json())
				}
				return
			}
			kind := TermData
			if msg.ctrl {
				kind = TermControl
			}
			if err := mc.WriteMsg(ctx, kind, msg.b); err != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// DialTermWS opens the terminal WebSocket of an agentd API without
// reading anything from it (for relaying; DialTerminal attaches).
func DialTermWS(ctx context.Context, r *Remote, o TermOpen) (TermMsgConn, error) {
	name := o.Name
	if name == "" {
		name = TermAgent
	}
	u := strings.TrimRight(r.Base, "/") + "/v1/sessions/" + url.PathEscape(o.Session) + "/terminals/" + url.PathEscape(name) + "/ws"
	if q := o.Query().Encode(); q != "" {
		u += "?" + q
	}
	ws, res, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPClient: r.HTTP})
	if err != nil {
		if res != nil && res.Body != nil {
			b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
			var e struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(b, &e) == nil && e.Error != "" {
				return nil, &httpError{res.StatusCode, fmt.Errorf("agentd: %s", e.Error)}
			}
		}
		return nil, err
	}
	ws.SetReadLimit(maxTermFrame)
	return WSMsgConn(ws), nil
}

// BridgeTerm relays terminal messages between a viewer and an upstream
// terminal connection until either ends. hello, if set, may rewrite the
// upstream's first (hello) message.
func BridgeTerm(ctx context.Context, viewer, upstream TermMsgConn, hello func(info *TermInfo)) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer viewer.Close()
	defer upstream.Close()
	go func() {
		defer cancel()
		for {
			kind, b, err := viewer.ReadMsg(ctx)
			if err != nil {
				return
			}
			if err := upstream.WriteMsg(ctx, kind, b); err != nil {
				return
			}
		}
	}()
	first := true
	for {
		kind, b, err := upstream.ReadMsg(ctx)
		if err != nil {
			return
		}
		if first && kind == TermControl && hello != nil {
			var c termControl
			if json.Unmarshal(b, &c) == nil && c.T == "hello" && c.Terminal != nil {
				hello(c.Terminal)
				b = c.json()
			}
		}
		first = false
		if err := viewer.WriteMsg(ctx, kind, b); err != nil {
			return
		}
	}
}

// proxyTermWS relays a viewer to the terminal of a session on a node.
// proxyMachineWS opens a shell on another machine: its agentd's own
// machine terminal, through the node's connection.
func (m *Manager) proxyMachineWS(w http.ResponseWriter, r *http.Request, o TermOpen, node string) {
	rt := m.router()
	if rt == nil {
		reply(w, nil, notFound(fmt.Errorf("no machine %s", node)))
		return
	}
	api, err := rt.API(node)
	if err != nil {
		reply(w, nil, err)
		return
	}
	id := o.Session
	o.Session = MachineTerm
	up, err := DialTermWS(r.Context(), api, o)
	if err != nil {
		reply(w, nil, err)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		up.Close()
		return
	}
	ws.SetReadLimit(maxTermFrame)
	BridgeTerm(r.Context(), WSMsgConn(ws), up, func(info *TermInfo) { info.Session = id })
}

func (m *Manager) proxyTermWS(w http.ResponseWriter, r *http.Request, o TermOpen) {
	api, local, err := m.nodeAPI(o.Session)
	if err != nil {
		reply(w, nil, err)
		return
	}
	id := o.Session
	o.Session = local
	up, err := DialTermWS(r.Context(), api, o)
	if err != nil {
		reply(w, nil, err)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		up.Close()
		return
	}
	ws.SetReadLimit(maxTermFrame)
	BridgeTerm(r.Context(), WSMsgConn(ws), up, func(info *TermInfo) { info.Session = id })
}
