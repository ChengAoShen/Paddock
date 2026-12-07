// Package fakeclaude is a stand-in for the `claude` binary in tests: a
// test binary re-runs itself as it (Main) when FAKE_CLAUDE=1. It speaks
// Claude Code's stream-json, calls the bridge's MCP server for a tool when
// a message says "use tool", and reports plan windows.
package fakeclaude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

// Active reports whether this process should act as claude.
func Active() bool { return os.Getenv("FAKE_CLAUDE") == "1" }

var out = bufio.NewWriter(os.Stdout)

func emit(v any) {
	b, _ := json.Marshal(v)
	out.Write(b)
	out.WriteByte('\n')
	out.Flush()
}

func ev(e map[string]any) {
	emit(map[string]any{"type": "stream_event", "event": e, "parent_tool_use_id": nil})
}

// Main runs the fake and exits.
func Main() {
	args := os.Args[1:]
	mcpURL, model := "", ""
	for i := 0; i < len(args)-1; i++ {
		switch args[i] {
		case "--mcp-config":
			var c struct {
				Servers map[string]struct {
					URL string `json:"url"`
				} `json:"mcpServers"`
			}
			_ = json.Unmarshal([]byte(args[i+1]), &c)
			mcpURL = c.Servers["paddock"].URL
		case "--model":
			model = args[i+1]
		}
	}
	if len(args) > 0 && args[0] == "-p" && !contains(args, "stream-json") {
		// a warm-up: plain -p with a json result
		io.ReadAll(os.Stdin)
		fmt.Println(`{"type":"result","is_error":false,"result":"hi"}`)
		os.Exit(0)
	}
	if !contains(args, "-p") {
		interactive(args, mcpURL)
		os.Exit(0)
	}
	emit(map[string]any{"type": "system", "subtype": "init", "model": model})
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 64<<20)
	n := 0
	for in.Scan() {
		var m struct {
			Message struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(in.Bytes(), &m) != nil {
			continue
		}
		var text strings.Builder
		for _, c := range m.Message.Content {
			text.WriteString(c.Text)
		}
		t := text.String()
		n++
		switch {
		case strings.Contains(t, "FAIL_LIMIT"):
			emit(map[string]any{"type": "rate_limit_event", "rate_limit_info": map[string]any{"status": "rejected", "resetsAt": 4102444800, "rateLimitType": "five_hour"}})
			emit(map[string]any{"type": "result", "is_error": true, "result": "You've hit your session limit"})
		case strings.Contains(t, "use tool"):
			message(fmt.Sprintf("msg_%d_a", n), nil, &toolCall{"toolu_fake1", "mcp__paddock__echo", `{"text":"ping"}`}, "tool_use")
			res := callTool(mcpURL, "echo", `{"text":"ping"}`)
			message(fmt.Sprintf("msg_%d_b", n), []string{"tool said: ", res}, nil, "end_turn")
			limits()
			emit(map[string]any{"type": "result", "is_error": false, "result": "done"})
		default:
			short := t
			if len(short) > 40 {
				short = short[len(short)-40:]
			}
			message(fmt.Sprintf("msg_%d", n), []string{"hello ", fmt.Sprintf("turn=%d dir=%s said=%q", n, os.Getenv("CLAUDE_CONFIG_DIR"), short)}, nil, "end_turn")
			limits()
			emit(map[string]any{"type": "result", "is_error": false, "result": "done"})
		}
	}
	os.Exit(0)
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

type toolCall struct{ id, name, input string }

func message(id string, texts []string, tc *toolCall, stop string) {
	ev(map[string]any{"type": "message_start", "message": map[string]any{"id": id, "type": "message", "role": "assistant", "model": "fake",
		"content": []any{}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 1}}})
	idx := 0
	if len(texts) > 0 {
		ev(map[string]any{"type": "content_block_start", "index": idx, "content_block": map[string]any{"type": "text", "text": ""}})
		for _, t := range texts {
			ev(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "text_delta", "text": t}})
		}
		ev(map[string]any{"type": "content_block_stop", "index": idx})
		idx++
	}
	if tc != nil {
		ev(map[string]any{"type": "content_block_start", "index": idx, "content_block": map[string]any{"type": "tool_use", "id": tc.id, "name": tc.name, "input": map[string]any{}}})
		ev(map[string]any{"type": "content_block_delta", "index": idx, "delta": map[string]any{"type": "input_json_delta", "partial_json": tc.input}})
		ev(map[string]any{"type": "content_block_stop", "index": idx})
	}
	ev(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop}, "usage": map[string]any{"output_tokens": 5}})
	ev(map[string]any{"type": "message_stop"})
}

func limits() {
	emit(map[string]any{"type": "rate_limit_event", "rate_limit_info": map[string]any{"status": "allowed", "resetsAt": 4102444800, "rateLimitType": "five_hour",
		"unifiedWindows": map[string]any{"five_hour": map[string]any{"utilization": 0.25, "resetsAt": 4102444800, "status": "allowed"},
			"seven_day": map[string]any{"utilization": 0.5, "resetsAt": 4102444800, "status": "allowed"}}}})
}

func rpc(url string, id int, method string, params any) map[string]any {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	resp, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out
}

func callTool(url, name, args string) string {
	rpc(url, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18"})
	list := rpc(url, 2, "tools/list", map[string]any{})
	if !strings.Contains(fmt.Sprint(list), name) {
		return "tool not listed"
	}
	res := rpc(url, 3, "tools/call", map[string]any{"name": name, "arguments": json.RawMessage(args)})
	r, _ := res["result"].(map[string]any)
	content, _ := r["content"].([]any)
	var sb strings.Builder
	for _, c := range content {
		if m, ok := c.(map[string]any); ok {
			sb.WriteString(fmt.Sprint(m["text"]))
		}
	}
	return sb.String()
}
