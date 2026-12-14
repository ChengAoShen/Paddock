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

// Codex's tool search, translated (magpie's toolsearch.go): the
// tool_search tool reaches another vendor as a plain function, the model's
// call to it comes back to Codex as a tool_search_call, and the next turn's
// tool_search_call and tool_search_output go as a tool_use and tool_result
// with the tools found offered after those sent.
func TestCodexToolSearchRoundTrip(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen.Store(string(b))
		sse(w,
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_s","name":"tool_search","input":{}}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"slack\",\"limit\":8.0}"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
	}))
	defer up.Close()
	var respSeen atomic.Value
	resp := httptest.NewServer(responsesUp(&respSeen))
	defer resp.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{
		{ID: "kimi", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"k3"}},
		{ID: "oa", Kind: "openai-responses", BaseURL: resp.URL, Keys: []string{"k"}, Models: []string{"g"}},
	}})
	search := `{"type":"tool_search","execution":"client","description":"Search MCP tools: mcp__slack.","parameters":{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"number"}}}}`
	first := func(model string, stream bool) string {
		return `{"model":"` + model + `","stream":` + map[bool]string{true: "true", false: "false"}[stream] + `,
		"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"post to slack"}]}],
		"tools":[{"type":"function","name":"exec_command","parameters":{"type":"object"}},` + search + `]}`
	}

	// the tool offered, the call returned as Codex's
	code, body := post(t, gw.URL+"/v1/responses", first("kimi/k3", true))
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	var m translate.MsgRequest
	json.Unmarshal([]byte(seen.Load().(string)), &m)
	if len(m.Tools) != 2 || m.Tools[1].Name != "tool_search" || m.Tools[1].Description != "Search MCP tools: mcp__slack." {
		t.Fatalf("upstream tools %+v", m.Tools)
	}
	if !strings.Contains(body, `"type":"tool_search_call"`) || !strings.Contains(body, `"execution":"client"`) ||
		!strings.Contains(body, `"arguments":{"limit":8,"query":"slack"}`) || strings.Contains(body, `"function_call`) {
		t.Fatalf("client stream: %s", body)
	}
	code, body = post(t, gw.URL+"/v1/responses", first("kimi/k3", false))
	var o struct {
		Output []map[string]any `json:"output"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &o) != nil || len(o.Output) != 1 || o.Output[0]["type"] != "tool_search_call" ||
		o.Output[0]["call_id"] != "toolu_s" || o.Output[0]["arguments"].(map[string]any)["query"] != "slack" {
		t.Fatalf("whole reply %d %s", code, body)
	}

	// the search's call and result: a tool_use and tool_result, the tools
	// found offered after those sent
	next := `{"model":"kimi/k3","stream":true,"tools":[{"type":"function","name":"exec_command","parameters":{"type":"object"}},` + search + `],
	"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"post to slack"}]},
	 {"type":"tool_search_call","call_id":"toolu_s","execution":"client","arguments":{"query":"slack","limit":8},"status":"completed"},
	 {"type":"tool_search_output","call_id":"toolu_s","execution":"client","status":"completed","tools":[
	  {"type":"namespace","name":"mcp__slack","description":"Slack","tools":[{"type":"function","name":"send","defer_loading":true,"parameters":{"type":"object","properties":{"text":{"type":"string"}}}}]}]}]}`
	if code, body = post(t, gw.URL+"/v1/responses", next); code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	up2 := seen.Load().(string)
	m = translate.MsgRequest{}
	json.Unmarshal([]byte(up2), &m)
	var names []string
	for _, tl := range m.Tools {
		names = append(names, tl.Name)
	}
	if strings.Join(names, ",") != "exec_command,tool_search,mcp__slack__send" || strings.Contains(up2, "defer_loading") {
		t.Fatalf("upstream tools %v: %s", names, up2)
	}
	if len(m.Messages) != 3 || m.Messages[1].Content[0].Type != "tool_use" || m.Messages[1].Content[0].Name != "tool_search" ||
		string(m.Messages[1].Content[0].Input) != `{"query":"slack","limit":8}` || m.Messages[2].Content[0].Type != "tool_result" ||
		!strings.Contains(up2, "These tools are now available to call: mcp__slack__send") {
		t.Fatalf("upstream messages: %s", up2)
	}
	// the fake model searches again: still a tool_search_call
	if !strings.Contains(body, `"type":"tool_search_call"`) {
		t.Fatalf("client stream: %s", body)
	}

	// another Responses API than the ChatGPT backend's gets the search as a
	// function, not the tool or its items
	if code, body = post(t, gw.URL+"/v1/responses", strings.Replace(next, "kimi/k3", "oa/g", 1)); code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	rs := respSeen.Load().(string)
	if strings.Contains(rs, `"tool_search_call"`) || strings.Contains(rs, `"tool_search_output"`) || strings.Contains(rs, `"type":"tool_search"`) ||
		!strings.Contains(rs, `"name":"tool_search"`) || !strings.Contains(rs, `"name":"mcp__slack__send"`) {
		t.Fatalf("responses upstream body: %s", rs)
	}
}
