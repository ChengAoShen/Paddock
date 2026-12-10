package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
)

// A conversation moved to another account (the first used up) still
// carries the first's sealed reasoning; the second refuses it, and the
// request is asked again there without it.
func TestForeignReasoningAskedAgainWithout(t *testing.T) {
	var seen atomic.Value
	good := responsesUp(&seen)
	var hits, refused atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") == "Bearer spent" {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","resets_in_seconds":3600}}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "encrypted_content") {
			refused.Add(1)
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"code":"invalid_encrypted_content","message":"The encrypted content for item rs_1 could not be verified.","type":"invalid_request_error"}}`)
			return
		}
		r.Body = io.NopCloser(strings.NewReader(string(b)))
		good(w, r)
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "oa", Kind: "openai-responses", BaseURL: up.URL, Keys: []string{"spent", "fresh"}, Models: []string{"g"}}}})
	code, body := post(t, gw.URL+"/v1/responses", `{"model":"oa/g","stream":true,"input":[
		{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},
		{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"SEALED-BY-SPENT"},
		{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hello"}]},
		{"type":"message","role":"user","content":[{"type":"input_text","text":"go on"}]}]}`)
	if code != 200 || !strings.Contains(body, "response.completed") {
		t.Fatalf("status %d: %s", code, body)
	}
	up1 := seen.Load().(string)
	if refused.Load() != 1 || hits.Load() != 3 || strings.Contains(up1, "SEALED") || !strings.Contains(up1, "go on") || !strings.Contains(up1, "hello") {
		t.Fatalf("hits %d refused %d, last body %s", hits.Load(), refused.Load(), up1)
	}
}
