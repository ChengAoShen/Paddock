package gateway

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"paddock/internal/config"
	"paddock/internal/pricing"
)

// Usage read as magpie reads it: Chat's cache under every vendor's name,
// a stream's prompt counted once however many chunks name it, Responses'
// cache write taken out of its input, a non-Claude vendor on Anthropic's
// wire that counted its cache inside its input counted once, and
// Anthropic's 1h writes priced at twice the input.
func TestUsageCacheCounts(t *testing.T) {
	chatSays := map[string][]string{
		// two chunks: the second names the prompt but not its cache
		"twice": {`data: {"id":"c","choices":[{"index":0,"delta":{"content":"hi"}}]}`,
			`data: {"id":"c","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":0,"prompt_tokens_details":{"cached_tokens":80,"cache_write_tokens":10}}}`,
			`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":5}}`,
			`data: [DONE]`},
		"deepseek": {`data: {"id":"c","choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"stop"}]}`,
			`data: {"id":"c","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":5,"prompt_cache_hit_tokens":70}}`, `data: [DONE]`},
		"fireworks": {`data: {"id":"c","choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"stop"}]}`,
			`data: {"id":"c","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":5,"num_cached_tokens":60}}`, `data: [DONE]`},
		// a relay in Anthropic's names counting less than its cache
		"relay": {`data: {"id":"c","choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":"stop"}]}`,
			`data: {"id":"c","choices":[],"usage":{"prompt_tokens":20,"completion_tokens":5,"cache_read_input_tokens":50,"cache_creation_input_tokens":30}}`, `data: [DONE]`},
	}
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 4096)
		n, _ := r.Body.Read(buf)
		for k, v := range chatSays {
			if strings.Contains(string(buf[:n]), `"`+k+`"`) {
				sse(w, v...)
				return
			}
		}
	}))
	defer chat.Close()
	resp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w, `event: response.output_item.added`+"\n"+`data: {"type":"response.output_item.added","item":{"type":"message","id":"m1"}}`,
			`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"hi"}`,
			`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"r","usage":{"input_tokens":100,"output_tokens":4,"input_tokens_details":{"cached_tokens":60,"cache_write_tokens":20}}}}`)
	}))
	defer resp.Close()
	anth := func(in, read int) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sse(w, `event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":`+strconv.Itoa(in)+`,"output_tokens":0,"cache_read_input_tokens":`+strconv.Itoa(read)+`}}}`,
				`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
				`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
				`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
				`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
		}))
	}
	inside, apart := anth(100, 90), anth(5, 90)
	defer inside.Close()
	defer apart.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{
		{ID: "ch", Kind: "openai-chat", BaseURL: chat.URL, Keys: []string{"k"}, Models: []string{"twice", "deepseek", "fireworks", "relay"}},
		{ID: "oa", Kind: "openai-responses", BaseURL: resp.URL, Keys: []string{"k"}, Models: []string{"g"}},
		{ID: "in", Kind: "anthropic", BaseURL: inside.URL, Keys: []string{"k"}, Models: []string{"glm-9"}},
		{ID: "ap", Kind: "anthropic", BaseURL: apart.URL, Keys: []string{"k"}, Models: []string{"glm-9"}},
	}})
	type want struct{ total, read, write int }
	for model, w := range map[string]want{
		"ch/twice": {100, 80, 10}, "ch/deepseek": {100, 70, 0}, "ch/fireworks": {100, 60, 0}, "ch/relay": {100, 50, 30},
		"oa/g": {100, 60, 20}, "in/glm-9": {100, 90, 0}, "ap/glm-9": {95, 90, 0},
	} {
		// a Chat client is relayed (the chat ones) or translated
		path, body := "/v1/chat/completions", `{"model":"`+model+`","stream":true,"messages":[{"role":"user","content":"hello there"}]}`
		if strings.HasPrefix(model, "in/") || strings.HasPrefix(model, "ap/") {
			path, body = "/v1/messages", `{"model":"`+model+`","max_tokens":10,"messages":[{"role":"user","content":"hello there"}]}`
		}
		if code, out := post(t, gw.URL+path, body); code != 200 {
			t.Fatalf("%s: status %d: %s", model, code, out)
		}
		var got *RouteEntry
		for _, e := range routesOf(t, gw.URL) {
			if e.Provider+"/"+e.Upstream == model {
				got = &e
				break
			}
		}
		if got == nil || got.InputTokens != w.total || got.CacheReadTokens != w.read || got.CacheWriteTokens != w.write {
			t.Errorf("%s: route %+v, want %+v", model, got, w)
		}
	}

	// an hour's write at twice the input, five minutes' at the write price
	tb := pricing.New(map[string]pricing.Price{"m": {Input: 1, Output: 1, CacheWrite: 1.25}}, 0)
	usd, _ := tb.Cost("m", pricing.Tokens{CacheWrite: 3_000_000, CacheWrite1h: 1_000_000})
	if math.Abs(usd-(2*1.25+1*2)) > 1e-9 {
		t.Errorf("1h writes cost %v", usd)
	}
}
