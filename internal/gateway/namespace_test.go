package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
	"paddock/internal/translate"
)

// Codex on another vendor's model: its MCP tools (a namespace) reach the
// Anthropic upstream flat, and the model's call to one comes back to Codex
// under its name and namespace, streamed or whole.
func TestCodexNamespacedToolsThroughAnthropic(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen.Store(string(b))
		sse(w,
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"mcp__paddock__report","input":{}}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"status\":\"done\"}"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "kimi", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"k3"}}}})
	req := func(stream bool) string {
		return `{"model":"kimi/k3","stream":` + map[bool]string{true: "true", false: "false"}[stream] + `,
		"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"report"}]}],
		"tools":[{"type":"function","name":"exec_command","parameters":{"type":"object"}},
		 {"type":"namespace","name":"mcp__paddock","description":"Tools in the mcp__paddock namespace.","tools":[
		  {"type":"function","name":"report","description":"Report to your lead.","strict":false,"parameters":{"type":"object","properties":{"status":{"type":"string"}}}},
		  {"type":"function","name":"delegate","parameters":{"type":"object"}}]}]}`
	}

	code, body := post(t, gw.URL+"/v1/responses", req(true))
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	var m translate.MsgRequest
	json.Unmarshal([]byte(seen.Load().(string)), &m)
	var names []string
	for _, tl := range m.Tools {
		names = append(names, tl.Name)
	}
	if strings.Join(names, ",") != "exec_command,mcp__paddock__report,mcp__paddock__delegate" {
		t.Fatalf("upstream tools %v", names)
	}
	if !strings.Contains(body, `"name":"report","namespace":"mcp__paddock"`) || strings.Contains(body, "mcp__paddock__report") {
		t.Fatalf("client stream: %s", body)
	}

	code, body = post(t, gw.URL+"/v1/responses", req(false))
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	var o translate.RespObject
	if err := json.Unmarshal([]byte(body), &o); err != nil || len(o.Output) != 1 || o.Output[0].Name != "report" || o.Output[0].Namespace != "mcp__paddock" {
		t.Fatalf("whole reply %s", body)
	}
}
