package nui_test

import (
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// The workspace is read again at the soonest rest's end or used-up
// window's renewal it shows: not at a past one, nor a window with room.
func TestNextRenewal(t *testing.T) {
	now := time.Now()
	w := &client.Workspace{Accounts: []client.Account{
		{ID: "a", RestUntil: now.Add(-time.Minute), Windows: []client.QuotaWindow{{Kind: "week", UsedPercent: 100, ResetAt: now.Add(3 * time.Hour)}}},
		{ID: "b", RestUntil: now.Add(2 * time.Hour), Windows: []client.QuotaWindow{{Kind: "5h", UsedPercent: 40, ResetAt: now.Add(time.Hour)}}},
	}}
	if got := nui.NextRenewal(w, now); !got.Equal(now.Add(2 * time.Hour)) {
		t.Fatalf("next %v, want b's rest end", got.Sub(now))
	}
	if got := nui.NextRenewal(w, now.Add(150*time.Minute)); !got.Equal(now.Add(3 * time.Hour)) {
		t.Fatalf("next %v, want a's week", got.Sub(now))
	}
	if got := nui.NextRenewal(w, now.Add(4*time.Hour)); !got.IsZero() {
		t.Fatalf("nothing waits, got %v", got)
	}
}
