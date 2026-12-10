package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"paddock/internal/config"
)

// overflowUp is the ChatGPT backend's answer to a conversation past the
// model's window: 200, then response.failed context_length_exceeded.
func overflowUp(mu *sync.Mutex, hits map[string]int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.Header.Get("Authorization")]++
		mu.Unlock()
		sse(w, `event: response.created`+"\n"+`data: {"type":"response.created","response":{"id":"r1"}}`,
			`event: response.failed`+"\n"+`data: {"type":"response.failed","response":{"id":"r1","status":"failed","error":{"code":"context_length_exceeded","message":"Your input exceeds the context window of this model. Please adjust your input and try again."}}}`)
	}
}

// An overflow in the stream is the request's fault: no account rests for
// it, no other is asked, and the agent is told in words it compacts on —
// Codex its own response.failed, Claude Code "prompt is too long".
func TestStreamOverflowRestsNoAccount(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	up := httptest.NewServer(overflowUp(&mu, hits))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "oa", Kind: "openai-responses", BaseURL: up.URL, Keys: []string{"k1", "k2"}, Models: []string{"g"}}}})

	// Codex (same format): its own response.failed, in its stream
	code, body := post(t, gw.URL+"/v1/responses", `{"model":"oa/g","stream":true,"input":"hi"}`)
	if code != 200 || !strings.Contains(body, `"code":"context_length_exceeded"`) || !strings.Contains(body, "response.failed") {
		t.Fatalf("codex: status %d: %s", code, body)
	}
	// Claude Code (translated): a 400 that says "prompt is too long"
	code, body = post(t, gw.URL+"/v1/messages", `{"model":"oa/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 400 || !strings.Contains(body, "prompt is too long") || !strings.Contains(body, "invalid_request_error") {
		t.Fatalf("claude: status %d: %s", code, body)
	}
	// a Chat client: the OpenAI code
	code, body = post(t, gw.URL+"/v1/chat/completions", `{"model":"oa/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 400 || !strings.Contains(body, `"code":"context_length_exceeded"`) {
		t.Fatalf("chat: status %d: %s", code, body)
	}
	mu.Lock()
	defer mu.Unlock()
	// one try each, every one on the first account: none rested
	if hits["Bearer k1"] != 3 || hits["Bearer k2"] != 0 {
		t.Fatalf("hits %v", hits)
	}
}
