package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A session's detail reuses the workspace last read instead of reading
// the gateway's and agentd's lists again for every change of an open
// conversation; an action (wake) has the watcher read it anew, and the
// detail then shows that.
func TestSessionReusesRecentWorkspace(t *testing.T) {
	var lists atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"claude","name":"Claude Code","icon":"claude","installed":true}]`)
	})
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		lists.Add(1)
		fmt.Fprint(w, `[{"id":"s1","agent":"claude","status":"running","created":"2026-12-08T09:00:00Z","updated":"2026-12-08T09:05:00Z"}]`)
	})
	mux.HandleFunc("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL, Name: "hubbox"})
	t.Cleanup(func() { l.Close() })
	ctx := context.Background()
	if _, err := l.Workspace(ctx); err != nil {
		t.Fatal(err)
	}
	base := lists.Load()
	for range 20 {
		d, err := l.Session(ctx, "s1")
		if err != nil {
			t.Fatal(err)
		}
		if d.Agent.ID != "s1" {
			t.Fatalf("agent %q", d.Agent.ID)
		}
	}
	if n := lists.Load() - base; n > 1 {
		t.Errorf("20 session reads listed the sessions %d times; want the recent workspace reused", n)
	}
	before := lists.Load()
	l.wake() // an action: the watcher reads anew
	deadline := time.Now().Add(10 * time.Second)
	for lists.Load() == before {
		if time.Now().After(deadline) {
			t.Fatal("a wake did not have the workspace read again")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
