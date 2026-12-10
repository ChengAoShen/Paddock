package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
)

// A 400 that says the key is out of credit is the key's, not the
// request's: that key rests and the next one answers.
func TestCreditRefusalFailsOver(t *testing.T) {
	var seen atomic.Value
	good := anthropicUp(t, &seen)
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("x-api-key") == "broke" {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits."}}`)
			return
		}
		good(w, r)
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"broke", "funded"}, Models: []string{"m"}}}})
	code, body := post(t, gw.URL+"/v1/messages", `{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "Hello") || hits.Load() != 2 {
		t.Fatalf("status %d, %d hits: %s", code, hits.Load(), body)
	}

	// a request the vendor refuses as such still goes back at once
	var badHits atomic.Int32
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		badHits.Add(1)
		w.WriteHeader(400)
		fmt.Fprint(w, `{"type":"error","error":{"type":"invalid_request_error","message":"messages: at least one message is required"}}`)
	}))
	defer bad.Close()
	gw = newGW(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: bad.URL, Keys: []string{"k1", "k2"}, Models: []string{"m"}}}})
	if code, body := post(t, gw.URL+"/v1/messages", `{"model":"a/m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`); code != 400 || badHits.Load() != 1 {
		t.Fatalf("status %d, %d hits: %s", code, badHits.Load(), body)
	}
}
