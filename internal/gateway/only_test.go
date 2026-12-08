package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
)

// Under /only/<kind>/ a bare model is served by that kind's providers
// alone: their accounts take over from each other, other vendors never.
func TestOnlyKind(t *testing.T) {
	var spentHits, otherHits atomic.Int32
	spent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		spentHits.Add(1)
		w.WriteHeader(429)
		fmt.Fprint(w, `{"type":"error","error":{"type":"rate_limit_error","message":"usage limit reached|4102444800"}}`)
	}))
	defer spent.Close()
	var seen atomic.Value
	other := chatUp(&seen)
	otherUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits.Add(1)
		other(w, r)
	}))
	defer otherUp.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{
		{ID: "a", Kind: "anthropic", BaseURL: spent.URL, Keys: []string{"k1", "k2"}, Models: []string{"m"}},
		{ID: "c", Kind: "openai-chat", BaseURL: otherUp.URL, Keys: []string{"x"}, Models: []string{"m"}},
	}})
	body := `{"model":"m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`

	code, _ := post(t, gw.URL+"/only/anthropic/v1/messages", body)
	if code == 200 || otherHits.Load() != 0 {
		t.Fatalf("only anthropic: status %d, other vendor hit %d times", code, otherHits.Load())
	}
	if spentHits.Load() != 2 {
		t.Fatalf("both accounts of the kind should be tried, got %d", spentHits.Load())
	}
	// Without the prefix the pool moves on to the other vendor.
	if code, b := post(t, gw.URL+"/v1/messages", body); code != 200 || otherHits.Load() == 0 {
		t.Fatalf("pool: status %d, other hits %d: %s", code, otherHits.Load(), b)
	}
}
