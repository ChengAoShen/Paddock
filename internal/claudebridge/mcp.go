package claudebridge

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// The MCP server Claude Code calls the agent's tools through.
//
// A tool the agent's ToolSearch loaded while a run waited on a call comes
// with the call's results (findWaiting adds it to the run). Claude Code is
// told the tools changed (notifications/tools/list_changed, as magpie's
// tuitools does): in the answer to the call, an SSE stream with the
// notification first, or on the GET stream it holds open, and the answer
// waits up to listWait for it to list them again, so its next request
// offers the tool.

// listWait is how long a call's answer waits for Claude Code to list the
// tools again, once told they changed.
var listWait = 5 * time.Second

const listChanged = `{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`

func (b *Bridge) server() (string, error) {
	b.srvOnce.Do(func() {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			b.srvErr = err
			return
		}
		b.addr = ln.Addr().String()
		mux := http.NewServeMux()
		mux.HandleFunc("/mcp/{token}", b.mcp)
		go func() { _ = (&http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}).Serve(ln) }()
	})
	return b.addr, b.srvErr
}

func (b *Bridge) mcp(w http.ResponseWriter, req *http.Request) {
	b.mu.Lock()
	r := b.byToken[req.PathValue("token")]
	b.mu.Unlock()
	if r == nil {
		http.Error(w, "no such run", http.StatusNotFound)
		return
	}
	if req.Method == http.MethodGet && strings.Contains(req.Header.Get("Accept"), "text/event-stream") {
		r.notifications(w, req)
		return
	}
	if req.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(io.LimitReader(req.Body, 64<<20)).Decode(&msg); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(msg.ID) == 0 { // a notification
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var result any
	var rpcErr map[string]any
	switch msg.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		result = map[string]any{"protocolVersion": p.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{"listChanged": true}},
			"serverInfo": map[string]any{"name": "paddock", "version": "1"}}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		r.lonce.Do(func() { close(r.listed) })
		r.mu.Lock()
		tools := r.tools
		if r.relisted != nil {
			// answered before the call waiting on it goes on
			defer close(r.relisted)
			r.relisted = nil
		}
		r.mu.Unlock()
		if tools == nil {
			tools = []map[string]any{}
		}
		result = map[string]any{"tools": tools}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			Meta      struct {
				Use string `json:"claudecode/toolUseId"`
			} `json:"_meta"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		res, err := r.call(req.Context(), p.Name, p.Arguments, p.Meta.Use)
		if err != nil {
			rpcErr = map[string]any{"code": -32000, "message": err.Error()}
			break
		}
		content := res.content
		if len(content) == 0 {
			content = []map[string]any{{"type": "text", "text": ""}}
		}
		result = map[string]any{"content": content, "isError": res.isError}
		if r.tellToolsChanged(w, req) {
			writeEvent(w, map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
			return
		}
	default:
		rpcErr = map[string]any{"code": -32601, "message": "method not found: " + msg.Method}
	}
	out := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
	if rpcErr != nil {
		out["error"] = rpcErr
	} else {
		out["result"] = result
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// tellToolsChanged tells Claude Code the run's tools changed since it
// listed them, if they did, and waits for it to list them again: in the
// answer to its call (req), an SSE stream it says it reads, whose answer
// event the caller then writes (true); else on its GET stream, if it
// holds one open.
func (r *run) tellToolsChanged(w http.ResponseWriter, req *http.Request) bool {
	r.mu.Lock()
	if !r.toolsChanged {
		r.mu.Unlock()
		return false
	}
	r.toolsChanged = false
	done := make(chan struct{})
	r.relisted = done
	notify := r.notify
	r.mu.Unlock()
	sse := strings.Contains(req.Header.Get("Accept"), "text/event-stream")
	switch {
	case sse:
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		writeEvent(w, json.RawMessage(listChanged))
	case notify != nil:
		select {
		case notify <- struct{}{}:
		default:
		}
	default:
		r.mu.Lock()
		r.relisted = nil
		r.mu.Unlock()
		r.b.opt.Log.Info("claude bridge: the run's tools changed and Claude Code has no stream to be told on")
		return false
	}
	select {
	case <-done:
	case <-time.After(listWait):
		r.b.opt.Log.Info("claude bridge: Claude Code didn't list the run's tools again", "waited", listWait)
	case <-req.Context().Done():
	case <-r.dead:
	}
	return sse
}

// writeEvent writes one SSE message event and flushes it.
func writeEvent(w http.ResponseWriter, v any) {
	b, _ := json.Marshal(v)
	_, _ = w.Write([]byte("event: message\ndata: " + string(b) + "\n\n"))
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// notifications is the GET stream Claude Code may hold open for what the
// server tells it unasked: list_changed, once the run's tools change.
func (r *run) notifications(w http.ResponseWriter, req *http.Request) {
	ch := make(chan struct{}, 1)
	r.mu.Lock()
	r.notify = ch
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		if r.notify == ch {
			r.notify = nil
		}
		r.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	for {
		select {
		case <-ch:
			writeEvent(w, json.RawMessage(listChanged))
		case <-req.Context().Done():
			return
		case <-r.dead:
			return
		}
	}
}
