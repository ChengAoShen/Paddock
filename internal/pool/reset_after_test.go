package pool

import (
	"testing"
	"time"
)

// Google says when its quota comes back in the 429's words; the account
// rests until then, not 15 minutes at a time.
func TestResetAfterWords(t *testing.T) {
	for body, want := range map[string]time.Duration{
		`{"error":{"code":429,"message":"You have exhausted your capacity on this model. Your quota will reset after 3h19m30s.","status":"RESOURCE_EXHAUSTED"}}`: 3*time.Hour + 19*time.Minute + 30*time.Second,
		`{"error":{"code":429,"message":"Individual quota reached. Resets in 1h18m40s","status":"RESOURCE_EXHAUSTED"}}`:                                          time.Hour + 18*time.Minute + 40*time.Second,
		`{"error":{"code":429,"message":"Your quota will reset after 45s.","status":"RESOURCE_EXHAUSTED"}}`:                                                      45 * time.Second,
	} {
		kind, reset := Classify(429, nil, []byte(body))
		if kind != FailQuota || reset.IsZero() {
			t.Fatalf("%s: %v %v", body, kind, reset)
		}
		if got := time.Until(reset); got < want-5*time.Second || got > want {
			t.Errorf("%s: reset in %v, want %v", body, got, want)
		}
	}
}
