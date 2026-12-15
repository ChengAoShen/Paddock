package client

import (
	"testing"
	"time"
)

// A Hub that does not answer is tried twice soon, then less and less
// often, up to goneMax.
func TestGoneWait(t *testing.T) {
	var got []time.Duration
	total := time.Duration(0)
	for g := 1; total < 10*time.Minute; g++ {
		d := goneWait(g, watchOffline)
		got = append(got, d)
		total += d
	}
	if got[0] != watchOffline || got[1] != watchOffline || got[2] != 2*watchOffline {
		t.Fatalf("first waits %v", got[:3])
	}
	// before: every 10 s, 60 tries in 10 minutes
	if len(got) > 8 {
		t.Fatalf("%d tries in the first 10 minutes: %v", len(got), got)
	}
	if goneWait(40, watchOffline) != goneMax {
		t.Fatal("no bound")
	}
}
