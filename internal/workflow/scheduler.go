package workflow

import (
	"sync"
	"time"
)

// grace is how late a run may start and still count as on time.
const grace = 2 * time.Minute

// scheduler arms one timer for the earliest due schedule rule; when it
// fires it starts what is due, then re-arms. Nothing runs between due
// times.
type scheduler struct {
	e    *Engine
	wake chan struct{}
	done chan struct{}
	wg   sync.WaitGroup

	mu    sync.Mutex
	timer Timer
	armed time.Time // when the timer fires (zero: not armed)
}

func newScheduler(e *Engine) *scheduler {
	s := &scheduler{e: e, wake: make(chan struct{}, 1), done: make(chan struct{})}
	s.wg.Add(1)
	go s.loop()
	s.kick()
	return s
}

func (s *scheduler) kick() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *scheduler) close() {
	close(s.done)
	s.wg.Wait()
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
	}
	s.mu.Unlock()
}

func (s *scheduler) loop() {
	defer s.wg.Done()
	for {
		select {
		case <-s.done:
			return
		case <-s.wake:
			s.tick()
		}
	}
}

// Armed is when the scheduler's timer fires next (zero when idle).
func (e *Engine) Armed() time.Time {
	e.sched.mu.Lock()
	defer e.sched.mu.Unlock()
	return e.sched.armed
}

// tick starts the due schedule rules and re-arms the timer.
func (s *scheduler) tick() {
	e := s.e
	e.rulesMu.Lock()
	now := e.clock.Now()
	list, err := listJSON[AutoRule](e.db, "rules")
	if err != nil {
		e.rulesMu.Unlock()
		e.log.Warn("rules", "err", err)
		return
	}
	var earliest time.Time
	for _, r := range list {
		if r.When.Kind != WhenSchedule || r.Disabled {
			continue
		}
		c, err := r.cron()
		if err != nil {
			continue
		}
		changed := false
		if r.NextRun == nil {
			n := c.Next(now)
			r.NextRun, changed = &n, true
		} else if !r.NextRun.After(now) {
			s.fire(&r, c, now)
			changed = true
		}
		if changed {
			r.Updated = now.UTC()
			_ = e.db.putJSON("rules", r.ID, r, r.Created)
			e.ev.publish(EvRule, r)
		}
		if r.NextRun != nil && !r.NextRun.IsZero() && (earliest.IsZero() || r.NextRun.Before(earliest)) {
			earliest = *r.NextRun
		}
	}
	e.rulesMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.armed = time.Time{}
	if earliest.IsZero() {
		return
	}
	d := earliest.Sub(now)
	if d > e.opts.MaxTimer {
		// Monotonic timers stop while the machine sleeps: wake up now and
		// then to compare with the wall clock.
		d = e.opts.MaxTimer
	}
	if d < 0 {
		d = 0
	}
	s.armed = now.Add(d)
	s.timer = e.clock.AfterFunc(d, s.kick)
}

// fire starts a due schedule rule's runs per its missed policy and moves
// its next run past now.
func (s *scheduler) fire(r *AutoRule, c *Cron, now time.Time) {
	due := c.Between(r.NextRun.Add(-time.Second), now, 0)
	onTime, missed := 0, 0
	for _, t := range due {
		if now.Sub(t) <= grace {
			onTime = 1
		} else {
			missed++
		}
	}
	n := onTime
	switch r.When.Missed {
	case MissedOnce:
		if onTime == 0 && missed > 0 {
			n = 1
		}
	case MissedAll:
		n += min(missed, 5)
	}
	r.Skipped += onTime + missed - n
	for i := 0; i < n; i++ {
		if _, err := s.e.fireLocked(r, nil, false, nil); err != nil {
			if _, ok := err.(errOverlap); !ok {
				break
			}
		}
	}
	next := c.Next(now)
	r.NextRun = &next
}
