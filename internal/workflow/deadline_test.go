package workflow

import (
	"context"
	"testing"
	"time"

	"paddock/internal/pool"
)

func TestDeadlineRuleFiresEarlyOnExpiringQuota(t *testing.T) {
	rt := newFakeRT()
	now := time.Now().UTC().Truncate(time.Second)
	e, err := Open(Options{
		Home:    t.TempDir(),
		Runtime: rt,
		GitHub:  noGitHub{},
		IdleQuotas: func(context.Context) []pool.ExpiringQuota {
			return []pool.ExpiringQuota{{
				Provider:     "codex",
				AccountID:    "a1",
				RemainingPct: 70,
				ResetAt:      now.Add(2 * time.Hour),
				HoursLeft:    2,
			}}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	r, err := e.SaveRule(AutoRule{
		Name: "Wednesday slides",
		When: When{
			Kind:          WhenDeadline,
			Deadline:      now.Add(24 * time.Hour),
			BufferMinutes: 90,
			EventID:       "ev_slides",
			StartPolicy:   "before_deadline",
		},
		Where: Where{Dir: t.TempDir()},
		What:  What{Do: DoTask, Text: "Build slides before {{event.deadline_at}}"},
	})
	if err != nil {
		t.Fatal(err)
	}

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
		t.Fatalf("got %d runs, want 1 early run on expiring quota", len(runs))
	}
}
