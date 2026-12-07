package workflow

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Missed-run policies: what a schedule does about runs that fell due
// while the machine slept or agentd was not running.
const (
	MissedSkip = "skip" // drop them; run at the next time (default)
	MissedOnce = "once" // one catch-up run now
	MissedAll  = "all"  // one run per missed time (at most 5)
)

// grace is how late a run may start and still count as on time.
const grace = 2 * time.Minute

// Schedule starts a workflow on a cron schedule in a project. Each run is
// a new tree grouped under the schedule (runs and team tags carry its id).
type Schedule struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Workflow   string            `json:"workflow,omitempty"`
	Definition *Definition       `json:"definition,omitempty"`
	Project    string            `json:"project,omitempty"`
	Dir        string            `json:"dir,omitempty"`
	Goal       string            `json:"goal,omitempty"`
	Vars       map[string]string `json:"vars,omitempty"`
	Limits     *Limits           `json:"limits,omitempty"`
	Cron       string            `json:"cron"`
	TZ         string            `json:"tz,omitempty"` // IANA zone; default the machine's
	Missed     string            `json:"missed,omitempty"`
	// Overlap: "skip" (default) starts no run while the previous one is
	// still going; "allow" starts it anyway.
	Overlap string `json:"overlap,omitempty"`
	Paused  bool   `json:"paused,omitempty"`

	NextRun   *time.Time `json:"next_run,omitempty"`
	LastRun   *time.Time `json:"last_run,omitempty"`
	LastRunID string     `json:"last_run_id,omitempty"`
	LastError string     `json:"last_error,omitempty"`
	Runs      int        `json:"runs"`
	Skipped   int        `json:"skipped,omitempty"` // missed runs dropped
	Created   time.Time  `json:"created"`
	Updated   time.Time  `json:"updated"`
}

func (s *Schedule) cron() (*Cron, error) { return ParseCron(s.Cron, s.TZ) }

func (s *Schedule) validate() error {
	if strings.TrimSpace(s.Cron) == "" {
		return errors.New("give a cron expression")
	}
	if _, err := s.cron(); err != nil {
		return err
	}
	switch s.Missed {
	case "", MissedSkip, MissedOnce, MissedAll:
	case "catchup", "catch-up", "catch_up":
		s.Missed = MissedOnce
	default:
		return fmt.Errorf("missed must be skip, once or all")
	}
	switch s.Overlap {
	case "", "skip", "allow":
	default:
		return fmt.Errorf("overlap must be skip or allow")
	}
	if s.Workflow == "" && s.Definition == nil {
		s.Workflow = KindSingle
	}
	return nil
}

// scheduler arms one timer for the earliest due schedule; when it fires
// it starts what is due, then re-arms. Nothing runs between due times.
type scheduler struct {
	e    *Engine
	wake chan struct{}
	done chan struct{}
	wg   sync.WaitGroup

	// rows serializes changes to the schedules (the timer's tick and the
	// API).
	rows sync.Mutex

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

// tick starts the due schedules and re-arms the timer.
func (s *scheduler) tick() {
	e := s.e
	s.rows.Lock()
	now := e.clock.Now()
	list, err := listJSON[Schedule](e.db, "schedules")
	if err != nil {
		s.rows.Unlock()
		e.log.Warn("schedules", "err", err)
		return
	}
	var earliest time.Time
	for _, sc := range list {
		if sc.Paused {
			continue
		}
		c, err := sc.cron()
		if err != nil {
			continue
		}
		changed := false
		if sc.NextRun == nil {
			n := c.Next(now)
			sc.NextRun, changed = &n, true
		} else if !sc.NextRun.After(now) {
			s.fire(&sc, c, now)
			changed = true
		}
		if changed {
			sc.Updated = now.UTC()
			_ = e.db.putJSON("schedules", sc.ID, sc, sc.Created)
			e.ev.publish(EvSchedule, sc)
		}
		if sc.NextRun != nil && !sc.NextRun.IsZero() && (earliest.IsZero() || sc.NextRun.Before(earliest)) {
			earliest = *sc.NextRun
		}
	}
	s.rows.Unlock()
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

// fire starts a due schedule's runs per its missed policy and moves its
// next run past now.
func (s *scheduler) fire(sc *Schedule, c *Cron, now time.Time) {
	due := c.Between(sc.NextRun.Add(-time.Second), now, 0)
	onTime, missed := 0, 0
	for _, t := range due {
		if now.Sub(t) <= grace {
			onTime = 1
		} else {
			missed++
		}
	}
	n := onTime
	switch sc.Missed {
	case MissedOnce:
		if onTime == 0 && missed > 0 {
			n = 1
		}
	case MissedAll:
		n += min(missed, 5)
	}
	sc.Skipped += onTime + missed - n
	for i := 0; i < n; i++ {
		if err := s.startRun(sc, now); err != nil {
			sc.LastError = err.Error()
			break
		}
	}
	next := c.Next(now)
	sc.NextRun = &next
}

func (s *scheduler) startRun(sc *Schedule, now time.Time) error {
	e := s.e
	if sc.Overlap != "allow" && sc.LastRunID != "" {
		if r, err := e.Run(sc.LastRunID); err == nil && !r.finished() {
			sc.Skipped++
			return nil
		}
	}
	vars := map[string]string{"scheduled_for": now.UTC().Format(time.RFC3339)}
	for k, v := range sc.Vars {
		vars[k] = v
	}
	r, err := e.Start(StartRequest{Workflow: sc.Workflow, Definition: sc.Definition, Project: sc.Project, Dir: sc.Dir, Goal: sc.Goal,
		Title: sc.Name, Vars: vars, Limits: sc.Limits, Schedule: sc.ID})
	if err != nil {
		return err
	}
	t := now.UTC()
	sc.LastRun, sc.LastRunID, sc.LastError = &t, r.ID, ""
	sc.Runs++
	return nil
}

// ---- schedules API ----

// Schedules lists the schedules.
func (e *Engine) Schedules() ([]Schedule, error) { return listJSON[Schedule](e.db, "schedules") }

// ScheduleByID finds a schedule.
func (e *Engine) ScheduleByID(id string) (Schedule, error) {
	var s Schedule
	return s, e.db.getJSON("schedules", id, &s)
}

// SaveSchedule creates (no id) or replaces a schedule; its next run is
// computed from now.
func (e *Engine) SaveSchedule(s Schedule) (Schedule, error) {
	e.sched.rows.Lock()
	defer e.sched.rows.Unlock()
	return e.saveSchedule(s)
}

func (e *Engine) saveSchedule(s Schedule) (Schedule, error) {
	if err := s.validate(); err != nil {
		return s, err
	}
	now := e.clock.Now()
	if s.ID == "" {
		s.ID = newID("sch_")
		s.Created = now.UTC()
	} else if old, err := e.ScheduleByID(s.ID); err == nil {
		s.Created, s.LastRun, s.LastRunID, s.Runs, s.Skipped = old.Created, old.LastRun, old.LastRunID, old.Runs, old.Skipped
	} else {
		s.Created = now.UTC()
	}
	if s.Name == "" {
		s.Name = firstNonEmpty(firstLine(s.Goal, 50), s.Workflow) + " (" + s.Cron + ")"
	}
	c, _ := s.cron()
	n := c.Next(now)
	s.NextRun = &n
	s.Updated = now.UTC()
	if err := e.db.putJSON("schedules", s.ID, s, s.Created); err != nil {
		return s, err
	}
	e.ev.publish(EvSchedule, s)
	e.sched.kick()
	return s, nil
}

// SetSchedulePaused pauses or resumes a schedule.
func (e *Engine) SetSchedulePaused(id string, paused bool) (Schedule, error) {
	e.sched.rows.Lock()
	defer e.sched.rows.Unlock()
	s, err := e.ScheduleByID(id)
	if err != nil {
		return s, err
	}
	s.Paused = paused
	return e.saveSchedule(s)
}

// DeleteSchedule removes a schedule (its runs stay in the history).
func (e *Engine) DeleteSchedule(id string) error {
	e.sched.rows.Lock()
	defer e.sched.rows.Unlock()
	if err := e.db.deleteRow("schedules", id); err != nil {
		return err
	}
	e.ev.publish(EvDeleted, map[string]string{"kind": "schedule", "id": id})
	e.sched.kick()
	return nil
}

// RunSchedule starts a schedule's workflow now (its timetable is kept).
func (e *Engine) RunSchedule(id string) (*Run, error) {
	e.sched.rows.Lock()
	defer e.sched.rows.Unlock()
	s, err := e.ScheduleByID(id)
	if err != nil {
		return nil, err
	}
	vars := map[string]string{"scheduled_for": e.clock.Now().UTC().Format(time.RFC3339), "manual": "true"}
	for k, v := range s.Vars {
		vars[k] = v
	}
	r, err := e.Start(StartRequest{Workflow: s.Workflow, Definition: s.Definition, Project: s.Project, Dir: s.Dir, Goal: s.Goal,
		Title: s.Name, Vars: vars, Limits: s.Limits, Schedule: s.ID})
	if err != nil {
		return nil, err
	}
	now := e.clock.Now().UTC()
	s.LastRun, s.LastRunID = &now, r.ID
	s.Runs++
	_ = e.db.putJSON("schedules", s.ID, s, s.Created)
	e.ev.publish(EvSchedule, s)
	return r, nil
}
