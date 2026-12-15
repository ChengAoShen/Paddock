package planner

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"paddock/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// Planning (what GET /v1/planner/plan serves) never changes an event:
// only the runner fires them.
func TestPlanHasNoSideEffects(t *testing.T) {
	s := openStore(t)
	ev, _ := s.CreateDeadline(store.Deadline{Title: "Due now", StartPolicy: store.StartNow, DeadlineAt: time.Now().Add(time.Hour)})
	before, _ := s.Deadline(ev.ID)
	events, _ := s.Deadlines(store.DeadlineFilter{})
	res := Plan(time.Now(), events, nil, PoolSnapshot{HealthyAccounts: 1, MaxRemainingPct: 90})
	if len(res.Items) != 1 || !res.Items[0].StartNow {
		t.Fatalf("plan: %+v", res)
	}
	if due := Due(time.Now(), events, res); len(due) != 1 {
		t.Fatalf("due = %v", due)
	}
	after, _ := s.Deadline(ev.ID)
	if after.Status != before.Status || !after.Updated.Equal(before.Updated) || after.RunID != "" {
		t.Fatalf("planning changed the event: %+v", after)
	}
}

// Due fires on the planned start even when the pool is unknown (the
// gateway did not answer), and never through a blocking risk.
func TestDueWithoutPoolAndBlocked(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	reached := store.Deadline{ID: "a", Title: "a", Status: store.DeadlinePending, DeadlineAt: now.Add(time.Hour), EstimatedMinutes: 60, BufferMinutes: 60}
	blocked := store.Deadline{ID: "b", Title: "b", Status: store.DeadlinePending, StartPolicy: store.StartNow, Failures: 2}
	evs := []store.Deadline{reached, blocked}
	res := Plan(now, evs, nil, PoolSnapshot{MaxRemainingPct: -1})
	due := Due(now, evs, res)
	if len(due) != 1 || due[0].ID != "a" {
		t.Fatalf("due = %+v", due)
	}
}

// A dispatch error records failed with why; the event does not fire again.
func TestRunnerRecordsFailure(t *testing.T) {
	s := openStore(t)
	ev, _ := s.CreateDeadline(store.Deadline{Title: "x", StartPolicy: store.StartNow, SessionID: "gone"})
	calls := 0
	r := NewRunner(RunnerOptions{Store: s, Dispatch: func(ctx context.Context, e store.Deadline) (Dispatched, error) {
		calls++
		return Dispatched{}, errors.Join(store.ErrTargetGone)
	}})
	r.Tick(context.Background())
	r.Tick(context.Background())
	got, _ := s.Deadline(ev.ID)
	if calls != 1 || got.Status != store.DeadlineFailed || got.Error != store.ErrTargetGone.Error() {
		t.Fatalf("calls %d, event %+v", calls, got)
	}
}
