package client

import (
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
