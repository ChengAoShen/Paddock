package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/klauspost/compress/zstd"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
	"paddock/internal/translate"
)

// ---- fake upstreams ----

func sse(w http.ResponseWriter, events ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, e := range events {
		fmt.Fprint(w, e, "\n\n")
	}
}

// anthropicText answers a whole Anthropic stream of one text block.
func anthropicText(w http.ResponseWriter, text string) {
	js, _ := json.Marshal(text)
	sse(w,
		`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":`+string(js)+`}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
		`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
}

// anthropicUp answers with text, or a tool call when tools are offered.
func anthropicUp(t *testing.T, seen *atomic.Value) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen.Store(string(b))
		if r.Header.Get("x-api-key") == "" {
			t.Errorf("anthropic upstream: no x-api-key")
		}
		var m translate.MsgRequest
		_ = json.Unmarshal(b, &m)
		if len(m.Tools) > 0 {
			sse(w,
				`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`,
				`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{}}}`,
				`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"city\":"}}`,
				`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"\"Paris\"}"}}`,
				`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
				`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`,
				`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
			return
		}
		sse(w,
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" world"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
	}
}

func chatUp(seen *atomic.Value) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen.Store(string(b))
		var c translate.ChatRequest
		_ = json.Unmarshal(b, &c)
		if len(c.Tools) > 0 {
			sse(w,
				`data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_9","type":"function","function":{"name":"get_weather","arguments":""}}]}}]}`,
				`data: {"id":"c1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"city\":\"Oslo\"}"}}]}}]}`,
				`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
				`data: {"id":"c1","choices":[],"usage":{"prompt_tokens":20,"completion_tokens":5,"total_tokens":25}}`,
				`data: [DONE]`)
			return
		}
		sse(w,
			`data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"thinking…"}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"Bonjour"}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`data: {"id":"c1","choices":[],"usage":{"prompt_tokens":20,"completion_tokens":5,"total_tokens":25}}`,
			`data: [DONE]`)
	}
}

func responsesUp(seen *atomic.Value) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen.Store(string(b))
		sse(w,
			`event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"resp_1"}}`,
			`event: response.output_item.added`+"\n"+`data: {"type":"response.output_item.added","item":{"type":"reasoning","id":"rs_1"}}`,
			`event: response.reasoning_summary_text.delta`+"\n"+`data: {"type":"response.reasoning_summary_text.delta","delta":"hmm"}`,
			`event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","item":{"type":"reasoning","id":"rs_1","encrypted_content":"ENC"}}`,
			`event: response.output_item.added`+"\n"+`data: {"type":"response.output_item.added","item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"ls"}}`,
			`event: response.function_call_arguments.delta`+"\n"+`data: {"type":"response.function_call_arguments.delta","item_id":"fc_1","delta":"{\"path\":\".\"}"}`,
			`event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","item":{"type":"function_call","id":"fc_1"}}`,
			`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":30,"output_tokens":4,"input_tokens_details":{"cached_tokens":10}}}}`)
	}
}

func newGW(t *testing.T, cfg *config.Config) *httptest.Server {
	t.Helper()
	_, s := newGateway(t, cfg)
	return s
}

func post(t *testing.T, url, body string) (int, string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// collect reads an Anthropic SSE response into a whole message.
func collectAnthropic(t *testing.T, body string) translate.MsgResponse {
	t.Helper()
	acc := &translate.Accumulator{}
	if err := translate.DecodeAnthropicStream(strings.NewReader(body), acc); err != nil {
		t.Fatal(err)
	}
	return acc.Resp
}

// ---- tests ----

func TestAnthropicToChatUpstream(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(chatUp(&seen))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "glm", Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"k1"}, Models: []string{"glm-5"}}}})

	code, body := post(t, gw.URL+"/v1/messages", `{"model":"glm/glm-5","max_tokens":100,"stream":true,"system":"be brief",
		"messages":[{"role":"user","content":[{"type":"text","text":"hi"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAA"}}]}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	msg := collectAnthropic(t, body)
	if len(msg.Content) != 2 || msg.Content[0].Type != "thinking" || msg.Content[1].Text != "Bonjour" {
		t.Fatalf("content: %+v", msg.Content)
	}
	if msg.StopReason != "end_turn" || msg.Usage.OutputTokens != 5 {
		t.Fatalf("stop %q usage %+v", msg.StopReason, msg.Usage)
	}
	up1 := seen.Load().(string)
	for _, want := range []string{`"role":"system","content":"be brief"`, `"model":"glm-5"`, `data:image/png;base64,AAAA`, `"stream":true`} {
		if !strings.Contains(up1, want) {
			t.Errorf("upstream body lacks %s: %s", want, up1)
		}
	}
}

func TestChatToolCallsToAnthropicClient(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(chatUp(&seen))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "p", Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"m"}}}})
	code, body := post(t, gw.URL+"/v1/messages", `{"model":"p/m","max_tokens":100,"stream":true,
		"tools":[{"name":"get_weather","input_schema":{"type":"object"}}],
		"messages":[{"role":"user","content":"weather?"}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	msg := collectAnthropic(t, body)
	if len(msg.Content) != 1 || msg.Content[0].Type != "tool_use" || string(msg.Content[0].Input) != `{"city":"Oslo"}` || msg.StopReason != "tool_use" {
		t.Fatalf("got %+v stop=%s", msg.Content, msg.StopReason)
	}
}

func TestResponsesClientToAnthropicUpstream(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(anthropicUp(t, &seen))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "kimi", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"k3"}}}})

	code, body := post(t, gw.URL+"/v1/responses", `{"model":"kimi/k3","stream":true,"instructions":"you are codex",
		"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"list files"}]}],
		"tools":[{"type":"function","name":"get_weather","parameters":{"type":"object"}}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	for _, want := range []string{"response.created", "response.output_item.added", `"type":"function_call"`,
		"response.function_call_arguments.delta", `"arguments":"{\"city\":\"Paris\"}"`, "response.completed"} {
		if !strings.Contains(body, want) {
			t.Errorf("client stream lacks %s", want)
		}
	}
	up1 := seen.Load().(string)
	if !strings.Contains(up1, `"system":[{"type":"text","text":"you are codex","cache_control":{"type":"ephemeral"}}]`) || !strings.Contains(up1, `"model":"k3"`) {
		t.Errorf("upstream body: %s", up1)
	}
}

func TestChatClientToResponsesUpstream(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(responsesUp(&seen))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "oa", Kind: "openai-responses", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"g"}}}})

	// Non-streaming chat client: one JSON answer.
	code, body := post(t, gw.URL+"/v1/chat/completions", `{"model":"oa/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	var c translate.ChatChunk
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatal(err, body)
	}
	m := c.Choices[0].Message
	if len(m.ToolCalls) != 1 || m.ToolCalls[0].Function.Name != "ls" || *c.Choices[0].FinishReason != "tool_calls" {
		t.Fatalf("got %s", body)
	}
	if c.Usage.PromptTokens != 30 || c.Usage.PromptTokensDetails.CachedTokens != 10 {
		t.Fatalf("usage %+v", c.Usage)
	}
	if !strings.Contains(seen.Load().(string), `"store":false`) {
		t.Errorf("upstream body: %s", seen.Load())
	}
}

func TestPassthroughSameFormat(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(responsesUp(&seen))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "oa", Kind: "openai-responses", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"g"}}}})
	code, body := post(t, gw.URL+"/v1/responses", `{"model":"oa/g","stream":true,"input":"hi","custom_field":42}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	// Relayed untouched: the upstream's own encrypted reasoning arrives as sent.
	if !strings.Contains(body, `"encrypted_content":"ENC"`) {
		t.Errorf("relay changed the stream: %s", body)
	}
	if up1 := seen.Load().(string); !strings.Contains(up1, `"custom_field":42`) || !strings.Contains(up1, `"model":"g"`) {
		t.Errorf("upstream body: %s", up1)
	}
}

func TestFailoverStopsAfterUpstreamReportsUsage(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stream bool
		usage  bool
	}{
		{"relay", true, true},
		{"aggregate", false, true},
		{"unstarted", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var freshHits atomic.Int32
			var seen atomic.Value
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-api-key") == "first" {
					failure := `event: error` + "\n" + `data: {"type":"error","error":{"type":"overloaded_error","message":"overloaded"}}`
					if tc.usage {
						sse(w, `event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":0,"cache_read_input_tokens":100,"output_tokens":0}}}`, failure)
					} else {
						sse(w, failure)
					}
					return
				}
				freshHits.Add(1)
				anthropicUp(t, &seen)(w, r)
			}))
			defer up.Close()
			gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"first", "fresh"}, Models: []string{"m"}}}})
			code, body := post(t, gw.URL+"/v1/messages", fmt.Sprintf(`{"model":"a/m","max_tokens":10,"stream":%t,"messages":[{"role":"user","content":"hi"}]}`, tc.stream))
			if tc.usage {
				if code != http.StatusBadGateway || !strings.Contains(body, "overloaded") || freshHits.Load() != 0 {
					t.Fatalf("status %d, fresh account hits %d: %s", code, freshHits.Load(), body)
				}
			} else if code != http.StatusOK || freshHits.Load() != 1 {
				t.Fatalf("status %d, fresh account hits %d: %s", code, freshHits.Load(), body)
			}
		})
	}
}

func TestFailoverToNextAccountAndGroup(t *testing.T) {
	var hits atomic.Int32
	var seen atomic.Value
	good := anthropicUp(t, &seen)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("x-api-key") == "spent" {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"type":"error","error":{"type":"rate_limit_error","message":"usage limit reached|4102444800"}}`)
			return
		}
		good(w, r)
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"spent", "fresh"}, Models: []string{"m"}}}})

	code, body := post(t, gw.URL+"/v1/messages", `{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "Hello") {
		t.Fatalf("status %d: %s", code, body)
	}
	if hits.Load() != 2 {
		t.Fatalf("want 2 upstream hits, got %d", hits.Load())
	}
	// The spent key now rests: the next request goes straight to the fresh one.
	hits.Store(0)
	post(t, gw.URL+"/v1/messages", `{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if hits.Load() != 1 {
		t.Fatalf("resting account was tried again: %d hits", hits.Load())
	}
	// The routing log has both, newest first: the failover, then the direct one.
	var log []RouteEntry
	resp, err := http.Get(gw.URL + "/paddock/routes")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&log); err != nil || len(log) != 2 {
		t.Fatalf("routes %v %+v", err, log)
	}
	if log[1].Status != 200 || !strings.HasPrefix(log[1].Reason, "failover") || log[1].Provider != "a" || log[0].Reason == log[1].Reason {
		t.Fatalf("routes %+v", log)
	}
}

func TestGroupMovesToNextProvider(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(529)
		fmt.Fprint(w, `{"type":"error","error":{"type":"overloaded_error","message":"overloaded"}}`)
	}))
	defer down.Close()
	var seen atomic.Value
	up := httptest.NewServer(chatUp(&seen))
	defer up.Close()
	gw := newGW(t, &config.Config{
		Providers: []config.Provider{
			{ID: "first", Kind: "anthropic", BaseURL: down.URL, Keys: []string{"k"}, Models: []string{"big"}},
			{ID: "second", Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"small"}},
		},
		Groups:  []config.Group{{ID: "coding", Models: []string{"first/big", "second/small"}}},
		Aliases: map[string]string{"claude-sonnet-5-5": "group/coding"},
	})
	code, body := post(t, gw.URL+"/v1/messages", `{"model":"claude-sonnet-5-5","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	var msg translate.MsgResponse
	if err := json.Unmarshal([]byte(body), &msg); err != nil {
		t.Fatal(err, body)
	}
	if msg.Model != "claude-sonnet-5-5" || msg.Content[len(msg.Content)-1].Text != "Bonjour" {
		t.Fatalf("got %+v", msg)
	}
}

func TestStreamErrorBeforeContentFailsOver(t *testing.T) {
	var n atomic.Int32
	var seen atomic.Value
	good := responsesUp(&seen)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			sse(w, `event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r"}}`,
				`event: response.failed`+"\n"+`data: {"type":"response.failed","response":{"error":{"code":"usage_limit_reached","message":"limit"}}}`)
			return
		}
		good(w, r)
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "oa", Kind: "openai-responses", BaseURL: up.URL, Keys: []string{"k1", "k2"}, Models: []string{"g"}}}})
	code, body := post(t, gw.URL+"/v1/responses", `{"model":"oa/g","stream":true,"input":"hi"}`)
	if code != 200 || !strings.Contains(body, "response.completed") || strings.Contains(body, "response.failed") {
		t.Fatalf("status %d: %s", code, body)
	}
}

func TestUnknownModel(t *testing.T) {
	gw := newGW(t, &config.Config{})
	code, body := post(t, gw.URL+"/v1/chat/completions", `{"model":"nope","messages":[{"role":"user","content":"hi"}]}`)
	if code != 404 || !strings.Contains(body, "nope") {
		t.Fatalf("status %d: %s", code, body)
	}
}

// Codex's WebSocket for the Responses API gets 426 Upgrade Required, which
// it takes quietly for HTTPS (a 405 it told in the conversation).
func TestResponsesWebSocketRefused(t *testing.T) {
	gw := newGW(t, &config.Config{})
	for _, path := range []string{"/v1/responses", "/s/abc/v1/responses", "/responses"} {
		req, _ := http.NewRequest("GET", gw.URL+path, nil)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUpgradeRequired {
			t.Errorf("%s: status %d", path, resp.StatusCode)
		}
	}
}

func TestClaudePassthrough(t *testing.T) {
	var auth atomic.Value
	var seen atomic.Value
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.Store(r.Header.Get("Authorization") + "|" + r.URL.Path)
		r.Header.Set("x-api-key", "x") // satisfy anthropicUp's check
		anthropicUp(t, &seen)(w, r)
	}))
	defer up.Close()
	f := false
	g, _ := New(&config.Config{Discover: &f}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	g.AnthropicBase = up.URL
	gw := httptest.NewServer(g.Handler())
	defer gw.Close()
	req, _ := http.NewRequest("POST", gw.URL+"/v1/messages?beta=true", strings.NewReader(`{"model":"claude-opus-5-5","max_tokens":5,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer sk-ant-oat01-abc")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(b), "Hello") {
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	if auth.Load() != "Bearer sk-ant-oat01-abc|/v1/messages" {
		t.Fatalf("upstream saw %v", auth.Load())
	}
}

// A provider with several endpoints answers each agent in its own format.
func TestMultiEndpointPicksAgentFormat(t *testing.T) {
	var seenA, seenC atomic.Value
	anth := anthropicUp(t, &seenA)
	chat := chatUp(&seenC)
	var paths []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/messages") {
			anth(w, r)
		} else {
			chat(w, r)
		}
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "mm", Keys: []string{"k"}, Models: []string{"m"},
		Endpoints: map[string]string{"anthropic": up.URL + "/anthropic", "chat": up.URL + "/v1"}}}})
	if code, body := post(t, gw.URL+"/v1/messages", `{"model":"mm/m","max_tokens":5,"stream":true,"messages":[{"role":"user","content":"hi"}]}`); code != 200 || !strings.Contains(body, "Hello") {
		t.Fatalf("anthropic: %d %s", code, body)
	}
	if code, body := post(t, gw.URL+"/v1/chat/completions", `{"model":"mm/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`); code != 200 || !strings.Contains(body, "Bonjour") {
		t.Fatalf("chat: %d %s", code, body)
	}
	if len(paths) != 2 || paths[0] != "/anthropic/v1/messages" || paths[1] != "/v1/chat/completions" {
		t.Fatalf("paths %v", paths)
	}
}

func TestPresetsResolve(t *testing.T) {
	for _, id := range []string{"minimax", "tencent", "zhipu", "kimi-code", "bailian", "volcengine", "deepseek", "ollama"} {
		f := false
		_, errs := New(&config.Config{Discover: &f, Providers: []config.Provider{{ID: id, Preset: id, Keys: []string{"sk-test"}}}},
			slog.New(slog.NewTextHandler(io.Discard, nil)))
		if len(errs) > 0 {
			t.Errorf("%s: %v", id, errs)
		}
	}
}

// Codex sends its Responses requests zstd-compressed.
func TestCompressedRequestBody(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(anthropicUp(t, &seen))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "kimi", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"k3"}}}})
	plain := `{"model":"kimi/k3","stream":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]}`
	enc, _ := zstd.NewWriter(nil)
	req, _ := http.NewRequest(http.MethodPost, gw.URL+"/v1/responses", bytes.NewReader(enc.EncodeAll([]byte(plain), nil)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "zstd")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "response.completed") {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	if up1, _ := seen.Load().(string); !strings.Contains(up1, `"model":"k3"`) {
		t.Fatalf("upstream body: %s", up1)
	}
}

// TestFailoverModes: "off" hands the first account's error to the agent;
// "quota" moves on only for quota errors; "on" moves on for any.
func TestFailoverModes(t *testing.T) {
	var seen atomic.Value
	good := anthropicUp(t, &seen)
	for _, c := range []struct {
		mode   string
		status int // what the first account answers
		hits   int
		code   int
	}{
		{"on", 500, 2, 200},
		{"quota", 500, 1, 500},
		{"quota", 429, 2, 200},
		{"off", 429, 1, 429},
	} {
		var hits atomic.Int32
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			if r.Header.Get("x-api-key") == "first" {
				w.WriteHeader(c.status)
				fmt.Fprint(w, `{"type":"error","error":{"type":"api_error","message":"upstream says no"}}`)
				return
			}
			good(w, r)
		}))
		gw := newGW(t, &config.Config{Failover: c.mode, Sticky: new(bool),
			Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"first", "second"}, Models: []string{"m"}, Strategy: "order"}}})
		code, body := post(t, gw.URL+"/v1/messages", `{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
		up.Close()
		if code != c.code || int(hits.Load()) != c.hits {
			t.Errorf("%s/%d: status %d hits %d, want %d and %d: %s", c.mode, c.status, code, hits.Load(), c.code, c.hits, body)
		}
	}
}

// TestPutSettings: the failover setting changes at run time and is written
// into gateway.json beside the user's other keys.
func TestPutSettings(t *testing.T) {
	path := settingsAt(t, t.TempDir(), `{"listen":"127.0.0.1:9","providers":[]}`)
	gw := newGW(t, &config.Config{})
	if c, b := do(t, "PUT", gw.URL+"/paddock/settings", `{"failover":"quota"}`); c != 200 {
		t.Fatalf("put: %d %s", c, b)
	}
	var st Status
	r2, _ := http.Get(gw.URL + "/paddock/status")
	json.NewDecoder(r2.Body).Decode(&st)
	r2.Body.Close()
	b, _ := os.ReadFile(path)
	if st.Failover != "quota" || !strings.Contains(string(b), `"failover": "quota"`) || !strings.Contains(string(b), `"listen": "127.0.0.1:9"`) {
		t.Fatalf("status %q, file %s", st.Failover, b)
	}
	if c, _ := do(t, "PUT", gw.URL+"/paddock/settings", `{"failover":"sometimes"}`); c != http.StatusBadRequest {
		t.Fatalf("bad value accepted: %d", c)
	}
}
