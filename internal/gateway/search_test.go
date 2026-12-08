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

// webSearchUp is an Anthropic API that searches: the server tool's blocks,
// then the answer.
func webSearchUp(seen *atomic.Value) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen.Store(string(b))
		sse(w,
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{}}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"query\":\"go version\"}"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":1,"content_block":{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[{"type":"web_search_result","url":"https://go.dev/dl","title":"All releases","encrypted_content":"ENC","page_age":null}]}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":1}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":2,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"Go 1.27"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":2}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7,"server_tool_use":{"web_search_requests":1}}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
	}
}

const searchBody = `{"model":"a/m","max_tokens":100,"stream":true,"tools":[{"type":"web_search_20250305","name":"web_search","max_uses":8,"allowed_domains":["go.dev"]}],` +
	`"tool_choice":{"type":"tool","name":"web_search"},"messages":[{"role":"user","content":"Perform a web search for the query: go version"}]}`

// An Anthropic API key provider is asked Anthropic's web search as the
// agent asked it, and its blocks reach the agent as they came.
func TestWebSearchPassesThroughToAnthropic(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(webSearchUp(&seen))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"m"}}}})
	code, body := post(t, gw.URL+"/v1/messages", searchBody)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	sent := seen.Load().(string)
	for _, want := range []string{`"type":"web_search_20250305"`, `"max_uses":8`, `"allowed_domains":["go.dev"]`, `"tool_choice":{"name":"web_search","type":"tool"}`} {
		if !strings.Contains(sent, want) {
			t.Errorf("upstream body lacks %s: %s", want, sent)
		}
	}
	for _, want := range []string{`"type":"server_tool_use"`, `"encrypted_content":"ENC"`, `"url":"https://go.dev/dl"`, `"web_search_requests":1`} {
		if !strings.Contains(body, want) {
			t.Errorf("reply lacks %s: %s", want, body)
		}
	}
}

// Translated (privacy masking, a non-streaming agent), the server tool's
// blocks keep their pages, and an error keeps its shape.
func TestWebSearchBlocksSurviveTranslation(t *testing.T) {
	var c translate.Content
	if err := json.Unmarshal([]byte(`{"type":"web_search_tool_result_error","error_code":"unavailable"}`), &c); err != nil || len(c) != 1 || c[0].ErrorCode != "unavailable" {
		t.Fatalf("%v %+v", err, c)
	}
	if b, _ := json.Marshal(c); string(b) != `{"type":"web_search_tool_result_error","error_code":"unavailable"}` {
		t.Fatalf("error written back as %s", b)
	}
	var blk translate.Block
	_ = json.Unmarshal([]byte(`{"type":"web_search_tool_result","tool_use_id":"s","content":[{"type":"web_search_result","url":"https://go.dev/dl","title":"All releases","encrypted_content":"ENC","page_age":null}]}`), &blk)
	b, _ := json.Marshal(blk)
	if !strings.Contains(string(b), `"url":"https://go.dev/dl"`) || !strings.Contains(string(b), `"encrypted_content":"ENC"`) || !strings.HasPrefix(strings.SplitN(string(b), `"content":`, 2)[1], "[") {
		t.Fatalf("%s", b)
	}
}

// Codex's web search (POST /v1/alpha/search) with no ChatGPT account to
// search on is answered, not failed (a failure ends Codex's turn): the
// tool's output says search is unavailable.
func TestAlphaSearchWithoutChatGPTSaysSo(t *testing.T) {
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: "http://127.0.0.1:1", Keys: []string{"k"}, Models: []string{"m"}}}})
	code, body := post(t, gw.URL+"/v1/alpha/search", `{"model":"a/m","commands":{"search_query":[{"q":"go version"}]}}`)
	if code != 200 || !strings.Contains(body, "Web search is unavailable") {
		t.Fatalf("status %d: %s", code, body)
	}
}
