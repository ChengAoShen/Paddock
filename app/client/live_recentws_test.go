package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// A session's detail reuses the workspace read a moment ago instead of
// reading the gateway's and agentd's lists again for every change of an
// open conversation; an action (wake) makes the next one read anew.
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
	l.wake() // an action: the next read is fresh
	before := lists.Load()
	if _, err := l.Session(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if lists.Load() == before {
		t.Error("after a wake the session's read reused the old workspace")
	}
}
