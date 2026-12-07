package relay

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestMDNSAdvertiseBrowse(t *testing.T) {
	hubID := "test-hub-" + time.Now().Format("150405.000000")
	adv, err := Advertise(hubID, 45678)
	if err != nil {
		t.Skipf("multicast unavailable: %v", err)
	}
	defer adv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	addrs, err := Browse(ctx, hubID)
	if err != nil {
		if len(localIPv4s()) == 0 {
			t.Skipf("no LAN interface: %v", err)
		}
		t.Fatal(err)
	}
	if !strings.HasSuffix(addrs[0], ":45678") {
		t.Fatalf("addrs %v", addrs)
	}
	// Another hub's ID does not match.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel2()
	if a, err := Browse(ctx2, "someone-else"); err == nil {
		t.Fatalf("found a hub that is not there: %v", a)
	}
}
