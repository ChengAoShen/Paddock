package planner

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"paddock/internal/store"
)

// countingNow is a runner's clock that counts its looks.
func countingNow(n *atomic.Int64) func() time.Time {
	return func() time.Time { n.Add(1); return time.Now() }
}

// With no event waiting, the runner sets no timer: a day passes with no
// look after the first. An event added wakes it (the store's signal),
// and one to start now fires at once.
func TestRunnerIdleSetsNoTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := openStore(t)
		var looks atomic.Int64
		fired := make(chan time.Time, 4)
		r := NewRunner(RunnerOptions{Store: s, Now: countingNow(&looks), Every: 30 * time.Second,
			Dispatch: func(ctx context.Context, ev store.Deadline) (Dispatched, error) {
				fired <- time.Now()
				return Dispatched{RunID: "run"}, nil
			}})
		r.Start()
		defer r.Close()
		synctest.Wait()
		if n := looks.Load(); n != 1 {
			t.Fatalf("%d looks at the start", n)
		}
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		if n := looks.Load(); n != 1 {
			t.Fatalf("an idle runner looked %d times in a day", n)
		}
		added := time.Now()
		if _, err := s.CreateDeadline(store.Deadline{Title: "now", StartPolicy: store.StartNow}); err != nil {
			t.Fatal(err)
		}
		select {
		case at := <-fired:
			if d := at.Sub(added); d > time.Second {
				t.Fatalf("fired %v after it was added", d)
			}
		case <-time.After(time.Minute):
			t.Fatal("not fired")
		}
	})
}

// An event planned to start later fires at that time, from one timer:
// the runner's Every is a day, so nothing else wakes it then.
func TestRunnerFiresAtThePlannedTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := openStore(t)
		start := time.Now()
		ev, err := s.CreateDeadline(store.Deadline{Title: "report", DeadlineAt: start.Add(3 * time.Hour), EstimatedMinutes: 60, BufferMinutes: 60})
		if err != nil {
			t.Fatal(err)
		}
		events, _ := s.Deadlines(store.DeadlineFilter{})
		planned := Plan(start, events, nil, PoolSnapshot{MaxRemainingPct: -1}).Items[0].PlannedStart
		if lead := planned.Sub(start); lead < 10*time.Minute {
			t.Fatalf("planned start %v from now: the test wants one ahead", lead)
		}
		var mu sync.Mutex
		var at []time.Time
		r := NewRunner(RunnerOptions{Store: s, Every: 24 * time.Hour,
			Dispatch: func(ctx context.Context, e store.Deadline) (Dispatched, error) {
				mu.Lock()
				at = append(at, time.Now())
				mu.Unlock()
				return Dispatched{RunID: "run"}, nil
			}})
		r.Start()
		defer r.Close()
		time.Sleep(planned.Sub(start) - time.Minute)
		synctest.Wait()
		mu.Lock()
		early := len(at)
		mu.Unlock()
		if early != 0 {
			t.Fatal("fired before its planned start")
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		if len(at) != 1 || !at[0].Equal(planned) {
			t.Fatalf("fired at %v, planned %v", at, planned)
		}
		if got, _ := s.Deadline(ev.ID); got.Status != store.DeadlineRunning {
			t.Fatalf("status %s", got.Status)
		}
	})
}
