package quotas

import (
	"testing"
	"time"

	"paddock/app/client"
)

// The next renewal is the earliest day not yet past; none set, none.
func TestNextRenewal(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.Local)
	accts := []client.Account{{Label: "a", Renews: "2026-12-01"}, {Label: "b", Renews: "2026-12-26"}, {Label: "c", Renews: "2026-12-12"}, {Label: "d"}}
	if a, ok := nextRenewal(accts, now); !ok || a.Label != "c" {
		t.Fatalf("got %v %v", a.Label, ok)
	}
	if _, ok := nextRenewal(accts[3:], now); ok {
		t.Fatal("none set, yet one")
	}
}
