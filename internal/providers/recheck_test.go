package providers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"paddock/internal/config"
)

// Recheck reads the vendor's list again at once; a model gone from it is
// Gone until a listing has it again. A list from config is never rechecked.
func TestRecheckDropsAModelGoneUpstream(t *testing.T) {
	var mu sync.Mutex
	list := []string{"a", "b"}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var data []map[string]string
		for _, m := range list {
			data = append(data, map[string]string{"id": m})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer up.Close()
	set := func(ms ...string) { mu.Lock(); list = ms; mu.Unlock() }

	p, err := NewKeyProvider(config.Provider{ID: "x", Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"k-123456789"}})
	if err != nil {
		t.Fatal(err)
	}
	if ms := p.Models(t.Context()); !slices.Equal(ms, []string{"a", "b"}) {
		t.Fatalf("models %v", ms)
	}
	if p.Recheck(t.Context(), "b") || p.Gone("b") {
		t.Fatal("b is still listed")
	}
	set("a")
	if !p.Recheck(t.Context(), "b") || !p.Gone("b") {
		t.Fatal("b gone upstream, not dropped")
	}
	if ms := p.Models(t.Context()); !slices.Equal(ms, []string{"a"}) {
		t.Fatalf("models kept %v", ms)
	}
	set("a", "b")
	p.Recheck(t.Context(), "a") // a listing that has b again
	if p.Gone("b") {
		t.Fatal("b back upstream, still gone")
	}

	fixed, _ := NewKeyProvider(config.Provider{ID: "y", Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"k-123456789"}, Models: []string{"z"}})
	if fixed.Recheck(t.Context(), "z") || fixed.Gone("z") {
		t.Fatal("a configured list was rechecked")
	}
}
