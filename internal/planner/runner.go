package planner

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"paddock/internal/store"
)

// The due-event runner. Before 0.0.21 nothing fired an Event: Evaluate
// only computed planned starts and risks, so a "one deadline" plan was a
// record that started no work. The runner, on the Hub, fires each due
// event once: it claims the event (store.ClaimEvent: one winner), hands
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
type Dispatch func(ctx context.Context, ev store.Event) (Dispatched, error)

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
	Every    time.Duration // default 30s
	Log      *slog.Logger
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
	return &Runner{o: o}
}

// Start ticks until Close.
func (r *Runner) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel, r.done = cancel, make(chan struct{})
	go func() {
		defer close(r.done)
		t := time.NewTicker(r.o.Every)
		defer t.Stop()
		for {
			r.Tick(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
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
func Due(now time.Time, events []store.Event, res PlanResult) []store.Event {
	byID := map[string]store.Event{}
	for _, ev := range events {
		byID[ev.ID] = ev
	}
	var out []store.Event
	for _, it := range res.Items {
		ev, ok := byID[it.EventID]
		if !ok || !(ev.Status == store.EventPending || ev.Status == store.EventScheduled || ev.Status == store.EventAtRisk) {
			continue
		}
		blocked := false
		for _, rk := range it.Risks {
			blocked = blocked || blocking(rk.Code)
		}
		if blocked {
			continue
		}
		if it.StartNow || ev.StartPolicy == store.EventStartNow ||
			!it.PlannedStart.IsZero() && !now.Before(it.PlannedStart) {
			out = append(out, ev)
		}
	}
	return out
}

// Tick fires what is due and follows what runs. It returns the events
// it fired.
func (r *Runner) Tick(ctx context.Context) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.o.Store
	if s == nil || r.o.Dispatch == nil {
		return nil
	}
	events, err := s.ListEvents(store.EventFilter{})
	if err != nil {
		r.o.Log.Warn("events runner: list", "err", err)
		return nil
	}
	now := r.o.Now().UTC()
	r.follow(events)
	res := Plan(now, events, nil, r.o.Snapshot(ctx))
	var fired []string
	for _, ev := range Due(now, events, res) {
		if ctx.Err() != nil {
			break
		}
		if r.fire(ctx, ev.ID, now) {
			fired = append(fired, ev.ID)
		}
	}
	return fired
}

// fire claims and dispatches one event.
func (r *Runner) fire(ctx context.Context, id string, now time.Time) bool {
	s := r.o.Store
	ev, ok, err := s.ClaimEvent(id, now)
	if err != nil || !ok {
		return false
	}
	d, err := r.o.Dispatch(ctx, ev)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, store.ErrTargetGone) {
			msg = store.ErrTargetGone.Error()
		}
		_, _ = s.FinishEvent(id, store.EventFailed, d.RunID, msg)
		r.o.Log.Info("event not started", "event", id, "err", msg)
		return true
	}
	_ = s.BindEvent(id, d.TaskID, d.TeamID)
	_, _ = s.UpdateEvent(id, func(e *store.Event) {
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

// follow moves running events on when their run ends: done → review (the
// person looks at what was delivered), failed → failed.
func (r *Runner) follow(events []store.Event) {
	if r.o.RunState == nil {
		return
	}
	for _, ev := range events {
		if ev.Status != store.EventRunning || ev.RunID == "" {
			continue
		}
		switch st, why := r.o.RunState(ev.RunID); st {
		case "done":
			_, _ = r.o.Store.FinishEvent(ev.ID, store.EventReview, "", "")
		case "failed":
			_, _ = r.o.Store.FinishEvent(ev.ID, store.EventFailed, "", why)
		}
	}
}
