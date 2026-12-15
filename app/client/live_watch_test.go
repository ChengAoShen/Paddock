package client

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A Hub reached through the relay is read less often, and much less
// while the app is in the background; this machine's own is not.
func TestWatchLimitsFollowRouteAndForeground(t *testing.T) {
	defer SetForeground(true)
	route := "relay"
	l := &Live{link: func() (string, string) { return route, "full" }}
	SetForeground(true)
	if lo, hi, _ := l.watchLimits(); lo != watchMinRelay || hi != watchMaxRelay {
		t.Fatalf("relay: %v %v", lo, hi)
	}
	route = "lan"
	if lo, hi, _ := l.watchLimits(); lo != watchMin || hi != watchMax {
		t.Fatalf("lan: %v %v", lo, hi)
	}
	wake := foregroundWake()
	SetForeground(false)
	if lo, hi, off := l.watchLimits(); lo != watchMinAway || hi != watchMaxAway || off != watchOfflineAway {
		t.Fatalf("away: %v %v %v", lo, hi, off)
	}
	local := &Live{}
	if lo, _, _ := local.watchLimits(); lo != watchMin {
		t.Fatalf("this machine's own: %v", lo)
	}
	SetForeground(true)
	select {
	case <-wake:
	case <-time.After(time.Second):
		t.Fatal("coming back did not wake the watchers")
	}
}

// An idle Hub's clocks (a node's heartbeat, the flow's now) and small
// wobbles of a node's load move on every read: none of it is a change,
// or the watcher stays at its shortest wait and every page redraws.
func TestWatchHashStableWhileIdle(t *testing.T) {
	var reads atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := reads.Add(1)
		now := time.Now().UTC().Add(time.Duration(n) * time.Second)
		switch r.URL.Path {
		case "/v1/agents", "/v1/sessions", "/v1/approvals":
			io.WriteString(w, "[]")
		case "/v1/nodes":
			fmt.Fprintf(w, `[{"name":"local","kind":"hub","status":"online","last_seen":%q,"info":{"hostname":"hub","load":%.3f}}]`,
				now.Format(time.RFC3339Nano), 0.30+float64(n%3)/1000)
		case "/paddock/flow":
			fmt.Fprintf(w, `{"now":%q,"windows":{"5m":[]}}`, now.Format(time.RFC3339Nano))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	l := NewLive(LiveOptions{Agentd: server.URL, Gateway: server.URL, HTTP: server.Client(), Kind: "hub"})
	defer l.Close()
	var first [32]byte
	for i := range 5 {
		w, err := l.Workspace(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if w.Flow == nil || len(w.Devices) == 0 || w.Devices[0].LastSeen.IsZero() {
			t.Fatalf("the fake Hub's flow and node were not read: %+v %+v", w.Flow, w.Devices)
		}
		h := workspaceWatchHash(w)
		if i == 0 {
			first = h
		} else if h != first {
			t.Fatalf("idle read %d changed the watch hash", i+1)
		}
	}
	// A real change still counts.
	w, _ := l.Workspace(t.Context())
	w.Devices[0].Online = false
	if workspaceWatchHash(w) == first {
		t.Fatal("a device going offline did not change the hash")
	}
}

func TestWatchHashStableForSingleNodeFallback(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	l := NewLive(LiveOptions{Agentd: server.URL, Gateway: server.URL, HTTP: server.Client(), Kind: "hub"})
	defer l.Close()
	first, err := l.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	second, err := l.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Devices) != 1 || first.Devices[0].ID != "this" {
		t.Fatalf("expected one fallback device, got %+v", first.Devices)
	}
	if workspaceWatchHash(first) != workspaceWatchHash(second) {
		t.Fatal("unchanged single-node workspace changed the watch hash")
	}
}
