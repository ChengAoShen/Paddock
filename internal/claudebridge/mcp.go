package claudebridge

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"time"
)

// The MCP server Claude Code calls the agent's tools through.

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
		result = map[string]any{"protocolVersion": p.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "paddock", "version": "1"}}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		r.lonce.Do(func() { close(r.listed) })
		tools := r.tools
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
