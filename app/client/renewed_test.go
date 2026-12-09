package client

import (
	"encoding/json"
	"testing"
	"time"
)

// A window read at 100 % whose reset has passed (the week renewed, the
// gateway not yet read it again) is no longer used up: the account does
// not rest, and no card says a reset time in the past.
func TestRenewedWindowIsNotRested(t *testing.T) {
	past := time.Now().Add(-10 * time.Minute)
	b, _ := json.Marshal(map[string]any{"providers": []any{map[string]any{"id": "claude", "kind": "claude", "accounts": []any{
		map[string]any{"id": "a", "label": "work", "rest_until": past,
			"windows": map[string]any{
				"seven_day": map[string]any{"kind": "week", "used_percent": 100, "reset_at": past},
				"five_hour": map[string]any{"kind": "5h", "used_percent": 30, "reset_at": time.Now().Add(time.Hour)}}}}}}})
	var s GatewayStatus
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	acc := s.Accounts()[0]
	if Resting(&acc, time.Now()) {
		t.Fatalf("resting: %+v", acc)
	}
	for _, w := range acc.Windows {
		if !w.ResetAt.IsZero() && w.ResetAt.Before(time.Now()) {
			t.Fatalf("a reset in the past shown: %+v", w)
		}
		if w.Kind == "week" && w.UsedPercent != 0 {
			t.Fatalf("renewed week still %v%%", w.UsedPercent)
		}
	}
	// read before the renewal, the account rests; after, by the clock alone
	w := Account{Windows: []QuotaWindow{{Kind: "week", UsedPercent: 100, ResetAt: past}}}
	if Resting(&w, time.Now()) {
		t.Fatal("QuotaLeft counted a renewed window")
	}
}
