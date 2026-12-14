package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"paddock/internal/config"
)

// A Chat or Responses request translated for an Anthropic-wire upstream is
// marked for the prompt cache: the system's end (or the last tool) and the
// last block of the last message, an hour for a Responses client on a
// Claude model unless it asked in_memory; a refused ttl is asked again
// without it, once, and the provider remembered (magpie's anthropic.go).
func TestCacheMarksOnTranslatedRequests(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	refuseTTL := false
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		refuse := refuseTTL && strings.Contains(string(b), `"ttl"`)
		mu.Unlock()
		if refuse {
			w.WriteHeader(400)
			io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"system.0.cache_control.ttl: Extra inputs are not permitted"}}`)
			return
		}
		sse(w,
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{
		{ID: "an", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"claude-sonnet-9", "kimi-k3"}},
		{ID: "relay", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"claude-sonnet-9"}},
	}})
	last := func() string {
		mu.Lock()
		defer mu.Unlock()
		return bodies[len(bodies)-1]
	}
	resp := func(model, extra string) string {
		return `{"model":"` + model + `","stream":true,"instructions":"You are Codex."` + extra + `,
		"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},
		 {"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]},
		 {"type":"message","role":"user","content":[{"type":"input_text","text":"again"}]}]}`
	}
	h1 := `"cache_control":{"type":"ephemeral","ttl":"1h"}`
	m5 := `"cache_control":{"type":"ephemeral"}`

	if code, body := post(t, gw.URL+"/v1/responses", resp("an/claude-sonnet-9", "")); code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	b := last()
	if strings.Count(b, h1) != 2 || !strings.Contains(b, `"text":"You are Codex.",`+h1) || !strings.Contains(b, `"text":"again",`+h1) {
		t.Fatalf("responses on claude: %s", b)
	}
	post(t, gw.URL+"/v1/responses", resp("an/claude-sonnet-9", `,"prompt_cache_retention":"in_memory"`))
	if b = last(); strings.Count(b, m5) != 2 || strings.Contains(b, "ttl") {
		t.Fatalf("in_memory: %s", b)
	}
	post(t, gw.URL+"/v1/responses", resp("an/kimi-k3", ""))
	if b = last(); strings.Count(b, m5) != 2 || strings.Contains(b, "ttl") {
		t.Fatalf("another vendor's model: %s", b)
	}
	// a Chat client with no system: the last tool and the last message
	post(t, gw.URL+"/v1/chat/completions", `{"model":"an/kimi-k3","stream":true,"tools":[{"type":"function","function":{"name":"a","parameters":{"type":"object"}}},{"type":"function","function":{"name":"get_weather","parameters":{"type":"object"}}}],"messages":[{"role":"user","content":"weather?"}]}`)
	if b = last(); strings.Count(b, m5) != 2 || !strings.Contains(b, `"name":"get_weather","input_schema":{"type":"object"},`+m5) || !strings.Contains(b, `"text":"weather?",`+m5) {
		t.Fatalf("chat: %s", b)
	}
	// an Anthropic client's own request is not marked
	post(t, gw.URL+"/v1/messages", `{"model":"an/claude-sonnet-9","max_tokens":10,"system":"s","messages":[{"role":"user","content":"hi"}]}`)
	if b = last(); strings.Contains(b, "cache_control") {
		t.Fatalf("anthropic client: %s", b)
	}

	// the ttl refused: once more without it, and not again
	mu.Lock()
	refuseTTL, bodies = true, nil
	mu.Unlock()
	if code, body := post(t, gw.URL+"/v1/responses", resp("relay/claude-sonnet-9", "")); code != 200 {
		t.Fatalf("refused ttl: status %d: %s", code, body)
	}
	mu.Lock()
	n := len(bodies)
	mu.Unlock()
	if b = last(); n != 2 || strings.Contains(b, "ttl") || strings.Count(b, m5) != 2 {
		t.Fatalf("asked again (%d): %s", n, b)
	}
	post(t, gw.URL+"/v1/responses", resp("relay/claude-sonnet-9", ""))
	mu.Lock()
	n = len(bodies)
	mu.Unlock()
	if n != 3 || strings.Contains(last(), "ttl") {
		t.Fatalf("provider not remembered: %d requests", n)
	}
}
