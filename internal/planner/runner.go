package planner

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"paddock/internal/changed"
	"paddock/internal/store"
)

// The due-event runner. Before 0.0.21 nothing fired an Event: Evaluate
// only computed planned starts and risks, so a "one deadline" plan was a
// record that started no work. The runner, on the Hub, fires each due
// event once: it claims the event (store.ClaimDeadline: one winner), hands
// it to Dispatch (the workflow engine: a new agent, or the agent that is
// there in SessionID), binds what started to the event and records the
// outcome. GET /v1/planner/plan stays read-only: only the runner fires.

// Dispatched is what firing an event started.
type Dispatched struct {
	RunID  string
	TeamID string
	TaskID string
}

// Dispatch starts an event's work.
type Dispatch func(ctx context.Context, ev store.Deadline) (Dispatched, error)

// RunState says how a run is doing: "running", "done" or "failed" (with
// why); "" when the run is unknown.
type RunState func(runID string) (state, why string)

// RunnerOptions configure a Runner.
type RunnerOptions struct {
	Store    *store.Store
	Dispatch Dispatch
	RunState RunState // optional: running events follow their run
	Snapshot func(ctx context.Context) PoolSnapshot
	Now      func() time.Time
	// Every is how often it looks while an event is waiting or running
	// (the pool, the machines and the runs it follows change without
	// telling it); default 30s. An event's planned start is looked at on
	// time, whatever Every. With no event waiting or running it sets no
	// timer and looks when the store's events change (Changed).
	Every time.Duration
	// Changed wakes the runner; default the store's DeadlinesChanged.
	Changed *changed.Signal
	Log     *slog.Logger
}

// Runner fires due events.
type Runner struct {
	o      RunnerOptions
	mu     sync.Mutex // one tick at a time
	cancel context.CancelFunc
	done   chan struct{}
}

// NewRunner makes a runner; Start runs it, Tick runs one pass.
func NewRunner(o RunnerOptions) *Runner {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Every <= 0 {
		o.Every = 30 * time.Second
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Snapshot == nil {
		o.Snapshot = func(context.Context) PoolSnapshot { return PoolSnapshot{MaxRemainingPct: -1} }
	}
	if o.Changed == nil && o.Store != nil {
		o.Changed = o.Store.DeadlinesChanged()
	}
	return &Runner{o: o}
}

// runnerSettle is how long the runner waits after its events change
// before it looks (a burst of writes is one look).
const runnerSettle = 300 * time.Millisecond

// Start runs the runner until Close: one look now, then one at the time
// the last look asked for (the next planned start, or Every while events
// wait or run; none when nothing does), and one after the store's events
// change.
func (r *Runner) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel, r.done = cancel, make(chan struct{})
	wake, stop := r.o.Changed.Subscribe()
	go func() {
		defer close(r.done)
		defer stop()
		t := time.NewTimer(time.Hour)
		defer t.Stop()
		for {
			if _, next := r.tick(ctx); next > 0 {
				t.Reset(next)
			} else {
				t.Stop()
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-wake:
				if !changed.Settle(ctx, wake, runnerSettle) {
					return
				}
			}
		}
	}()
}

// active: an event the runner still has to fire or follow.
func active(ev store.Deadline) bool {
	switch ev.Status {
	case store.DeadlinePending, store.DeadlineScheduled, store.DeadlineAtRisk, store.DeadlineRunning:
		return true
	}
	return false
}

// Close stops the runner and waits for its tick.
func (r *Runner) Close() {
	if r.cancel != nil {
		r.cancel()
		<-r.done
	}
}

// blocking risks keep a due event from firing (it stays at risk).
func blocking(c RiskCode) bool {
	return c == RiskMissingMaterials || c == RiskMachineOffline || c == RiskRepeatedFailures
}

// Due are the events of res that should fire at now.
func Due(now time.Time, events []store.Deadline, res PlanResult) []store.Deadline {
	byID := map[string]store.Deadline{}
	for _, ev := range events {
		byID[ev.ID] = ev
	}
	var out []store.Deadline
	for _, it := range res.Items {
		ev, ok := byID[it.EventID]
		if !ok || !(ev.Status == store.DeadlinePending || ev.Status == store.DeadlineScheduled || ev.Status == store.DeadlineAtRisk) {
			continue
		}
		blocked := false
		for _, rk := range it.Risks {
			blocked = blocked || blocking(rk.Code)
		}
		if blocked {
			continue
		}
		if it.StartNow || ev.StartPolicy == store.StartNow ||
			!it.PlannedStart.IsZero() && !now.Before(it.PlannedStart) {
			out = append(out, ev)
		}
	}
	return out
}

// Tick fires what is due and follows what runs. It returns the events
// it fired.
func (r *Runner) Tick(ctx context.Context) []string {
	fired, _ := r.tick(ctx)
	return fired
}

// tick is Tick; next is when to look again (0: only when the events
// change).
func (r *Runner) tick(ctx context.Context) (fired []string, next time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.o.Store
	if s == nil || r.o.Dispatch == nil {
		return nil, 0
	}
	events, err := s.Deadlines(store.DeadlineFilter{})
	if err != nil {
		r.o.Log.Warn("events runner: list", "err", err)
		return nil, r.o.Every
	}
	now := r.o.Now().UTC()
	if !slices.ContainsFunc(events, active) {
		return nil, 0 // nothing to fire or follow: no pool to ask, no timer
	}
	r.follow(events)
	res := Plan(now, events, nil, r.o.Snapshot(ctx))
	for _, ev := range Due(now, events, res) {
		if ctx.Err() != nil {
			break
		}
		if r.fire(ctx, ev.ID, now) {
			fired = append(fired, ev.ID)
		}
	}
	next = r.o.Every
	for _, it := range res.Items {
		if at := it.PlannedStart; at.After(now) && at.Sub(now) < next {
			next = at.Sub(now)
		}
	}
	return fired, next
}

// fire claims and dispatches one event.
func (r *Runner) fire(ctx context.Context, id string, now time.Time) bool {
	s := r.o.Store
	ev, ok, err := s.ClaimDeadline(id, now)
	if err != nil || !ok {
		return false
	}
	d, err := r.o.Dispatch(ctx, ev)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, store.ErrTargetGone) {
			msg = store.ErrTargetGone.Error()
		}
		_, _ = s.FinishDeadline(id, store.DeadlineFailed, d.RunID, msg)
		r.o.Log.Info("event not started", "event", id, "err", msg)
		return true
	}
	_ = s.BindDeadline(id, d.TaskID, d.TeamID)
	_, _ = s.UpdateDeadline(id, func(e *store.Deadline) {
		e.RunID, e.Error = d.RunID, ""
		if d.TeamID != "" {
			e.TeamID = d.TeamID
		}
		if d.TaskID != "" {
			e.TaskID = d.TaskID
		}
	})
	r.o.Log.Info("event fired", "event", id, "run", d.RunID, "session", ev.SessionID)
	return true
}

// follow moves running events on when their run ends: done → done (no
// review stage since 0.0.23: there is no acceptance), failed → failed.
func (r *Runner) follow(events []store.Deadline) {
	if r.o.RunState == nil {
		return
	}
	for _, ev := range events {
		if ev.Status != store.DeadlineRunning || ev.RunID == "" {
			continue
		}
		switch st, why := r.o.RunState(ev.RunID); st {
		case "done":
			_, _ = r.o.Store.FinishDeadline(ev.ID, store.DeadlineDone, "", "")
		case "failed":
			_, _ = r.o.Store.FinishDeadline(ev.ID, store.DeadlineFailed, "", why)
		}
	}
}
