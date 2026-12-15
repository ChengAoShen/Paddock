package workflow

import (
	"context"
	"testing"
	"time"

	"paddock/internal/pool"
)

func TestIdleExpiringQuotaRuleFiresOncePerResetWindow(t *testing.T) {
	rt := newFakeRT()
	resetAt := time.Now().Add(90 * time.Minute).Truncate(time.Second)
	quotas := []pool.ExpiringQuota{
		{
			Provider:     "codex",
			AccountID:    "acct1",
			Account:      "user@example.com",
			RemainingPct: 65,
			ResetAt:      resetAt,
			HoursLeft:    1.5,
			UrgencyScore: 43.3,
		},
	}
	e, err := Open(Options{
		Home:    t.TempDir(),
		Runtime: rt,
		GitHub:  noGitHub{},
		IdleQuotas: func(context.Context) []pool.ExpiringQuota {
			return quotas
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	r, err := e.SaveRule(AutoRule{
		Name:  "burn expiring codex",
		When:  When{Kind: WhenIdleQuota, Provider: "codex", MinRemaining: 40, MaxHours: 3},
		Where: Where{Dir: t.TempDir()},
		What:  What{Do: DoTask, Text: "Run nightly tests using {{event.summary}}"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.When.Interval.D() != 5*time.Minute {
		t.Fatalf("default interval = %v, want 5m", r.When.Interval.D())
	}

	// Wait briefly for the watcher's initial poll to fire a run.
	deadline := time.Now().Add(3 * time.Second)
	var runs []*Run
	for time.Now().Before(deadline) {
		runs, _ = e.RuleRuns(r.ID, 10)
		if len(runs) >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(runs) != 1 {
		t.Fatalf("got %d runs, want 1", len(runs))
	}
	if runs[0].Rule != r.ID {
		t.Fatalf("run rule = %q, want %q", runs[0].Rule, r.ID)
	}

	// Re-checking the same ResetAt window must NOT fire a duplicate run.
	rCur, err := e.RuleByID(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.trig.restart(rCur)
	time.Sleep(80 * time.Millisecond)
	if got, _ := e.RuleRuns(r.ID, 10); len(got) != 1 {
		t.Fatalf("restarted watcher fired duplicate run for same ResetAt: got %d runs", len(got))
	}
}
