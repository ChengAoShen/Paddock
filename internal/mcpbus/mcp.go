// Package mcpbus is the `paddock` MCP server agentd gives every agent
// session: the team bus (docs/PLAN.md §4, docs/CONCEPTS.md §10). It is a
// thin stdio proxy — tools/list answers from Tools, tools/call forwards to
// agentd's POST /v1/bus/call with the session's token — so every tool runs
// in agentd, next to the sessions, the store and the gateway.
//
// The package also has a small MCP client (Client), used by tests and the
// fake ACP agent to drive the server the way a real agent does.
package mcpbus

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// ProtocolVersion is the MCP revision this server speaks by default.
const ProtocolVersion = "2025-06-18"

// Content is one item of a tool result: Type "text" (Text) or "image"
// (Data base64, MimeType).
type Content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// Result is a tools/call result.
type Result struct {
	Content []Content `json:"content"`
	IsError bool      `json:"isError,omitempty"`
}

// Text makes a text result.
func Text(s string) Result { return Result{Content: []Content{{Type: "text", Text: s}}} }

// Errorf makes an error result (a tool failure the model should see).
func Errorf(format string, a ...any) Result {
	r := Text(fmt.Sprintf(format, a...))
	r.IsError = true
	return r
}

// Caller runs a tool.
type Caller func(ctx context.Context, tool string, args json.RawMessage) (Result, error)

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve speaks MCP over newline-delimited JSON-RPC on r/w until r ends.
// Tool calls run concurrently (wait_for_message blocks), and a
// notifications/cancelled cancels the call it names.
func Serve(ctx context.Context, r io.Reader, w io.Writer, name, version string, tools []Tool, call Caller) error {
	return ServeDynamic(ctx, r, w, name, version, func() []Tool { return tools }, call, nil)
}

// ServeDynamic is Serve with a tool list that may change: tools is asked
// at every tools/list, and each value on changed tells the client to ask
// again (notifications/tools/list_changed, MCP's listChanged).
func ServeDynamic(ctx context.Context, r io.Reader, w io.Writer, name, version string, tools func() []Tool, call Caller, changed <-chan struct{}) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wmu sync.Mutex
	send := func(m rpcMsg) {
		m.JSONRPC = "2.0"
		b, _ := json.Marshal(m)
		wmu.Lock()
		defer wmu.Unlock()
		_, _ = w.Write(append(b, '\n'))
	}
	reply := func(id json.RawMessage, v any, err *rpcError) {
		m := rpcMsg{ID: id, Error: err}
		if err == nil {
			m.Result, _ = json.Marshal(v)
		}
		send(m)
	}
	if changed != nil {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case _, ok := <-changed:
					if !ok {
						return
					}
					send(rpcMsg{Method: "notifications/tools/list_changed"})
				}
			}
		}()
	}
	var cmu sync.Mutex
	calls := map[string]context.CancelFunc{}
	var wg sync.WaitGroup
	defer wg.Wait()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var m rpcMsg
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			reply(json.RawMessage("null"), nil, &rpcError{Code: -32700, Message: err.Error()})
			continue
		}
		switch m.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(m.Params, &p)
			pv := ProtocolVersion
			if p.ProtocolVersion != "" {
				pv = p.ProtocolVersion // we only use tools, unchanged across revisions
			}
			reply(m.ID, map[string]any{
				"protocolVersion": pv,
				"capabilities":    map[string]any{"tools": map[string]any{"listChanged": changed != nil}},
				"serverInfo":      map[string]any{"name": name, "version": version},
				"instructions":    instructionsFor(tools()),
			}, nil)
		case "ping":
			reply(m.ID, map[string]any{}, nil)
		case "tools/list":
			reply(m.ID, map[string]any{"tools": tools()}, nil)
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if err := json.Unmarshal(m.Params, &p); err != nil {
				reply(m.ID, nil, &rpcError{Code: -32602, Message: err.Error()})
				continue
			}
			if len(p.Arguments) == 0 || string(p.Arguments) == "null" {
				p.Arguments = json.RawMessage("{}")
			}
			cctx, ccancel := context.WithCancel(ctx)
			key := string(m.ID)
			cmu.Lock()
			calls[key] = ccancel
			cmu.Unlock()
			wg.Add(1)
			go func(id json.RawMessage) {
				defer wg.Done()
				defer func() {
					cmu.Lock()
					delete(calls, key)
					cmu.Unlock()
					ccancel()
				}()
				res, err := call(cctx, p.Name, p.Arguments)
				if err != nil {
					res = Errorf("%v", err)
				}
				if res.Content == nil {
					res.Content = []Content{}
				}
				reply(id, res, nil)
			}(m.ID)
		case "notifications/cancelled":
			var p struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			_ = json.Unmarshal(m.Params, &p)
			cmu.Lock()
			if c := calls[string(p.RequestID)]; c != nil {
				c()
			}
			cmu.Unlock()
		default:
			if len(m.ID) > 0 && m.Method != "" {
				reply(m.ID, nil, &rpcError{Code: -32601, Message: "method not found: " + m.Method})
			}
			// other notifications (initialized, ...) need no answer
		}
	}
	cancel()
	if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}
