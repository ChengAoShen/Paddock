package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// A Hub from before bundles answers 404: the Live reads one by one as
// before, and does not ask again for a while.
func TestBundleFallsBackOnAnOlderHub(t *testing.T) {
	var bundleAsks, lists atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/bundle", func(w http.ResponseWriter, r *http.Request) {
		bundleAsks.Add(1)
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		lists.Add(1)
		fmt.Fprint(w, `[{"id":"s1","agent":"claude","status":"idle","created":"2026-12-08T09:00:00Z","updated":"2026-12-08T09:05:00Z"}]`)
	})
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL, Bundle: srv.URL, Kind: "hub"})
	t.Cleanup(func() { l.Close() })
	for range 3 {
		w, err := l.Workspace(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(w.Agents) != 1 {
			t.Fatalf("%d agents", len(w.Agents))
		}
	}
	if n := bundleAsks.Load(); n != 1 {
		t.Fatalf("asked an older Hub for a bundle %d times", n)
	}
	if lists.Load() < 3 {
		t.Fatal("the reads did not go one by one")
	}
}
