package client

import (
	"testing"
	"time"
)

// An account used up that goes on on its credits is not resting: ChatGPT
// spends them (a tester's Codex account, shown as used up and blocked).
func TestRestingOnCredits(t *testing.T) {
	now := time.Now()
	a := &Account{Windows: []QuotaWindow{{Kind: "week", UsedPercent: 100, ResetAt: now.Add(48 * time.Hour)}}}
	if !Resting(a, now) {
		t.Fatal("used up, no credits: not resting")
	}
	a.Credits = &Credits{On: true, Balance: 350, Told: true}
	if Resting(a, now) {
		t.Error("used up on credits: resting")
	}
	a.RestUntil = now.Add(time.Hour)
	if !Resting(a, now) {
		t.Error("a rest the pool holds: not resting")
	}
}
