package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"paddock/internal/config"
)

// A Chat upstream the user added by its address (or OpenAI's, Mistral's)
// gets a prompt_cache_key for the conversation: the client's own when it
// sent one, else a hash of the session, the same every turn. A 400 naming
// it is asked again without it, and the provider is not sent it again
// (magpie's ownCacheKey).
func TestChatPromptCacheKey(t *testing.T) {
	var mu sync.Mutex
	var keys []string
	refuse := false
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		k, _ := m["prompt_cache_key"].(string)
		mu.Lock()
		keys = append(keys, k)
		no := refuse && k != ""
		mu.Unlock()
		if no {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"Unrecognized request argument supplied: prompt_cache_key","type":"invalid_request_error"}}`)
			return
		}
		sse(w, `data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`,
			`data: {"id":"c1","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}`, `data: [DONE]`)
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "mine", Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"m"}}}})
	send := func(path, body, session string) {
		t.Helper()
		req, _ := http.NewRequest("POST", gw.URL+path, strings.NewReader(body))
		req.Header.Set("x-paddock-session", session)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("status %d: %s", resp.StatusCode, out)
		}
	}
	last := func() string {
		mu.Lock()
		defer mu.Unlock()
		return keys[len(keys)-1]
	}
	chat := `{"model":"mine/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`
	msgs := `{"model":"mine/m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`
	uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

	send("/v1/chat/completions", chat, "s1")
	k1 := last()
	send("/v1/messages", msgs, "s1")
	if !uuid.MatchString(k1) || last() != k1 {
		t.Fatalf("keys %q, %q", k1, last())
	}
	if send("/v1/messages", msgs, "s2"); last() == k1 {
		t.Fatalf("another session, the same key")
	}
	send("/v1/chat/completions", `{"model":"mine/m","stream":true,"prompt_cache_key":"client-own","messages":[{"role":"user","content":"hi"}]}`, "s1")
	if last() != "client-own" {
		t.Fatalf("relayed: the client's key lost: %q", last())
	}
	send("/v1/responses", `{"model":"mine/m","stream":true,"prompt_cache_key":"codex-thread","input":"hi"}`, "s1")
	if last() != "codex-thread" {
		t.Fatalf("translated: the client's key lost: %q", last())
	}

	mu.Lock()
	refuse, keys = true, nil
	mu.Unlock()
	send("/v1/messages", msgs, "s1")
	mu.Lock()
	got := append([]string(nil), keys...)
	mu.Unlock()
	if len(got) != 2 || got[0] == "" || got[1] != "" {
		t.Fatalf("refused key: asked %q", got)
	}
	send("/v1/chat/completions", chat, "s1")
	if last() != "" {
		t.Fatalf("the refusal not remembered: %q", last())
	}
}
