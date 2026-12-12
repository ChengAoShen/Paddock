package client

import (
	"net/http"
	"net/http/httptest"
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
