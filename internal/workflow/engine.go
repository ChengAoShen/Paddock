package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"paddock/internal/netproxy"
	"paddock/internal/pool"
	"paddock/internal/store"
)

// Run statuses.
const (
	RunRunning = "running"
	RunPaused  = "paused"  // by the person, or agentd stopped (resumes on start)
	RunWaiting = "waiting" // a limit was hit: an approval item asks whether to continue
	RunDone    = "done"
	RunFailed  = "failed"
	RunStopped = "stopped"
)

// Reasons a run paused that make it resume by itself when agentd starts.
const reasonShutdown = "agentd stopped"

// Step statuses.
const (
	StepRunning = "running"
	StepDone    = "done"
	StepFailed  = "failed"
	StepStopped = "stopped" // its run was stopped in the middle of it
)

// Run is one start of a workflow: one tree.
type Run struct {
	ID       string            `json:"id"`
	Workflow string            `json:"workflow,omitempty"`
	Kind     string            `json:"kind"`
	Name     string            `json:"name"`
	Badges   Badges            `json:"badges,omitempty"`
	Project  string            `json:"project,omitempty"`
	Dir      string            `json:"dir,omitempty"`
	Goal     string            `json:"goal,omitempty"`
	Vars     map[string]string `json:"vars,omitempty"`
	Status   string            `json:"status"`
	Reason   string            `json:"reason,omitempty"`
	Team     string            `json:"team,omitempty"`
	Root     string            `json:"root,omitempty"` // first session of the tree
	// Rule is the rule that started it. Schedule and Trigger are what
	// started a run before there were rules (the rule has their id now).
	Rule string `json:"rule,omitempty"`
	// Chain is the rules that led to it, its own last (a done rule
	// fired by the work an earlier rule's run gave a place).
	Chain    []string        `json:"chain,omitempty"`
	Schedule string          `json:"schedule,omitempty"`
	Trigger  string          `json:"trigger,omitempty"`
	Event    json.RawMessage `json:"event,omitempty"` // what fired it
	Def      Definition      `json:"def"`
	// Limits are the effective limits (raised when the person continues).
	Limits    Limits   `json:"limits"`
	Iteration int      `json:"iteration"`
	Steps     []Step   `json:"steps"`
	Cost      float64  `json:"cost"`
	Elapsed   Duration `json:"elapsed"` // running time, without pauses
	Approval  string   `json:"approval,omitempty"`
	// Asking are the approval items the run's agents wait on a person for
	// (an edit or command their permission mode does not allow by
	// itself): a run that is running but asking goes no further until
	// someone answers them in the approval queue. Filled in when read.
	Asking []Ask `json:"asking,omitempty"`
	// Interrupted: a turn of the run was cancelled (a duration limit, a
	// pause "now"); team runs tell their lead to continue on resume.
	Interrupted bool `json:"interrupted,omitempty"`
	// State is the runner's own (watch: what it has seen).
	State   json.RawMessage `json:"state,omitempty"`
	Started time.Time       `json:"started"`
	Updated time.Time       `json:"updated"`
	Ended   *time.Time      `json:"ended,omitempty"`
}

// Step is one node's work in a run: a loop iteration, an author or review
// round, a pipeline stage, a watch event.
type Step struct {
	N       int        `json:"n"`
	Kind    string     `json:"kind"` // iteration, author, review, stage, event, lead
	Name    string     `json:"name,omitempty"`
	Session string     `json:"session,omitempty"`
	Agent   string     `json:"agent,omitempty"`
	Model   string     `json:"model,omitempty"`
	Status  string     `json:"status"`
	Verdict string     `json:"verdict,omitempty"` // met / not_met, approve / changes, done / failed
	Summary string     `json:"summary,omitempty"`
	Cost    float64    `json:"cost,omitempty"`
	Marker  string     `json:"marker,omitempty"`
	Prompt  string     `json:"prompt,omitempty"`
	Started time.Time  `json:"started"`
	Ended   *time.Time `json:"ended,omitempty"`
}

func (r *Run) finished() bool {
	return r.Status == RunDone || r.Status == RunFailed || r.Status == RunStopped
}

func (r *Run) sessions() []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range r.Steps {
		if s.Session != "" && !seen[s.Session] {
			seen[s.Session] = true
			out = append(out, s.Session)
		}
	}
	if r.Root != "" && !seen[r.Root] {
		out = append(out, r.Root)
	}
	return out
}

func (r *Run) clone() *Run {
	c := *r
	c.Steps = append([]Step(nil), r.Steps...)
	return &c
}

// ProjectResolver finds a project's checkout on this machine.
type ProjectResolver func(project string) (dir string, err error)

// ApprovalSink mirrors limit items into another approval queue (agentd's:
// see AgentdSink); answers come back through Engine.Answer. Remove is
// called when an item ends (decision continue or stop; "" when it was
// dropped with its run).
type ApprovalSink interface {
	Add(p Pending)
	Remove(id, decision string)
}

// Options configure an Engine.
type Options struct {
	// Home is Paddock's directory: the database is Home/workflows.db.
	Home    string
	Runtime Runtime
	Clock   Clock
	HTTP    *http.Client
	// GitHub answers the GitHub API (nil: the user's gh login).
	GitHub   GitHub
	Projects ProjectResolver
	Sink     ApprovalSink
	// IdleQuotas supplies live expiring periodic subscription quotas from the
	// gateway for idle_expiring_quota rules and future planners.
	IdleQuotas func(context.Context) []pool.ExpiringQuota
	// MaxTimer caps the scheduler's timer, so a wall-clock jump (the
	// machine slept: monotonic timers stop with it) is noticed within it.
	// Default 15m.
	MaxTimer time.Duration
	// NoResume keeps runs that agentd's stop interrupted paused.
	NoResume bool
	Log      *slog.Logger
}

// Engine runs workflows, schedules and triggers.
type Engine struct {
	opts  Options
	db    *db
	rt    Runtime
	clock Clock
	log   *slog.Logger
	ev    hub

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	runs    map[string]*runCtl // live runs
	pending map[string]Pending
	closed  bool

	// rulesMu serializes changes to the rules (the scheduler's tick, the
	// watchers' firings, the API).
	rulesMu sync.Mutex
	sched   *scheduler
	trig    *triggerSet
}

type runCtl struct {
	run     *Run // guarded by Engine.mu
	cancel  context.CancelFunc
	pause   bool   // pause after the current step
	stop    bool   // stop requested
	limit   string // duration limit hit while running
	stopped chan struct{}
}

// Open opens the engine: loads saved state, resumes runs agentd's stop
// interrupted, arms the scheduler and starts the triggers.
func Open(opts Options) (*Engine, error) {
	if opts.Home == "" {
		return nil, errors.New("workflow: no home directory")
	}
	if opts.Clock == nil {
		opts.Clock = SystemClock{}
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.HTTP == nil {
		opts.HTTP = netproxy.Client(2 * time.Minute)
	}
	if opts.MaxTimer <= 0 {
		opts.MaxTimer = 15 * time.Minute
	}
	if opts.GitHub == nil {
		opts.GitHub = NewGitHubClient(opts.HTTP)
	}
	d, err := openDB(filepath.Join(opts.Home, "workflows.db"))
	if err != nil {
		return nil, err
	}
	e := &Engine{opts: opts, db: d, rt: opts.Runtime, clock: opts.Clock, log: opts.Log,
		runs: map[string]*runCtl{}, pending: map[string]Pending{}}
	e.ctx, e.cancel = context.WithCancel(context.Background())
	// Schedules, triggers and watches saved by an older Paddock become
	// rules; loops still going end (the session goal replaced them). Once:
	// the old tables go with it.
	if d.oldTables() {
		if err := e.migrate(); err != nil {
			e.log.Warn("workflow: moving schedules, triggers and watches to rules", "err", err)
		}
	}
	if ps, err := listJSON[Pending](d, "approvals"); err == nil {
		for _, p := range ps {
			e.pending[p.ID] = p
			if opts.Sink != nil {
				opts.Sink.Add(p)
			}
		}
	}
	// Runs that were running when agentd stopped (or crashed) continue.
	for _, st := range []string{RunRunning, RunPaused} {
		list, _ := d.runs(RunFilter{Status: st, Limit: 1000})
		for _, r := range list {
			if st == RunPaused && r.Reason != reasonShutdown {
				continue
			}
			// agentd's stop ended its sessions' turns: a team run's lead
			// is told to carry on (loops and the rest prompt their step
			// again when they find its session ended).
			r.Interrupted = true
			if e.rt == nil || opts.NoResume {
				r.Status, r.Reason = RunPaused, reasonShutdown
				_ = d.putRun(r)
				continue
			}
			r.Status, r.Reason = RunRunning, ""
			e.launch(r)
		}
	}
	e.sched = newScheduler(e)
	e.trig = newTriggerSet(e)
	return e, nil
}

// Close stops the scheduler, triggers and runs (runs come back paused and
// resume on the next Open) and waits for every goroutine to end.
func (e *Engine) Close() error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil
	}
	e.closed = true
	e.mu.Unlock()
	e.sched.close()
	e.trig.close()
	e.cancel()
	e.wg.Wait()
	e.ev.closeAll()
	return store.CloseDB(e.db.DB)
}

// Events streams the engine's events after since.
func (e *Engine) Events(ctx context.Context, since int64) <-chan Event {
	return e.ev.subscribe(ctx, since)
}

// ---- definitions ----

// Workflows lists the built-ins and the saved templates.
func (e *Engine) Workflows() ([]Definition, error) {
	saved, err := e.db.workflows()
	return append(Builtins(), saved...), err
}

// Workflow finds a built-in or saved workflow.
func (e *Engine) Workflow(id string) (Definition, error) {
	for _, b := range Builtins() {
		if b.ID == id {
			return b, nil
		}
	}
	return e.db.workflow(id)
}

// SaveWorkflow creates (no id) or replaces a custom template.
func (e *Engine) SaveWorkflow(def Definition) (Definition, error) {
	for _, b := range Builtins() {
		if def.ID == b.ID {
			return def, fmt.Errorf("%q is built in; save a copy under another id", def.ID)
		}
	}
	if strings.TrimSpace(def.Name) == "" {
		return def, errors.New("give the workflow a name")
	}
	chk := def
	if err := chk.Validate(); err != nil {
		return def, err
	}
	now := e.clock.Now().UTC()
	if def.ID == "" {
		def.ID = newID("wf_")
		def.Created = now
	} else if old, err := e.db.workflow(def.ID); err == nil {
		def.Created = old.Created
	} else {
		def.Created = now
	}
	def.Builtin = false
	def.Updated = now
	if err := e.db.putWorkflow(def); err != nil {
		return def, err
	}
	e.ev.publish(EvWorkflow, def)
	return def, nil
}

// DeleteWorkflow removes a saved template.
func (e *Engine) DeleteWorkflow(id string) error {
	if err := e.db.deleteRow("workflows", id); err != nil {
		return err
	}
	e.ev.publish(EvDeleted, map[string]string{"kind": "workflow", "id": id})
	return nil
}

// ---- starting runs ----

// StartRequest starts a workflow.
type StartRequest struct {
	// Workflow is a built-in or saved workflow's id; Definition, when
	// given, is used instead (or overlays the workflow's settings that it
	// sets: kind-specific blocks, members, limits).
	Workflow   string            `json:"workflow,omitempty"`
	Definition *Definition       `json:"definition,omitempty"`
	Project    string            `json:"project,omitempty"`
	Dir        string            `json:"dir,omitempty"`
	Goal       string            `json:"goal,omitempty"`
	Title      string            `json:"title,omitempty"`
	Vars       map[string]string `json:"vars,omitempty"`
	Limits     *Limits           `json:"limits,omitempty"`

	// Set by rules: the rule, its badge (schedule, trigger, watch) and
	// the event that fired it.
	Rule      string          `json:"rule,omitempty"`
	RuleBadge string          `json:"-"`
	Chain     []string        `json:"-"`
	Event     json.RawMessage `json:"event,omitempty"`
}

func (e *Engine) resolve(req StartRequest) (Definition, error) {
	var def Definition
	if req.Workflow == KindLoop {
		req.Workflow = KindGoal // the loop is gone: a goal does its work
	}
	if req.Workflow != "" {
		d, err := e.Workflow(req.Workflow)
		if err != nil {
			return def, fmt.Errorf("workflow %s: %w", req.Workflow, err)
		}
		def = d
	}
	if o := req.Definition; o != nil {
		if req.Workflow == "" {
			def = *o
		} else {
			overlay(&def, o)
		}
	}
	if def.Kind == "" && req.Workflow == "" && req.Definition == nil {
		def.Kind = KindSingle
	}
	if req.Goal != "" {
		def.Goal = req.Goal
	}
	if req.Title != "" {
		def.Title = req.Title
	}
	if req.Project != "" {
		def.Project = req.Project
	}
	if req.Dir != "" {
		def.Dir = req.Dir
	}
	if req.Limits != nil {
		def.Limits = *req.Limits
	}
	if err := def.Validate(); err != nil {
		return def, err
	}
	if def.Dir == "" && def.Project != "" && e.opts.Projects != nil {
		dir, err := e.opts.Projects(def.Project)
		if err != nil {
			return def, fmt.Errorf("project %s: %w", def.Project, err)
		}
		def.Dir = dir
	}
	if def.Dir == "" && def.Place != "" && e.rt != nil {
		cur, _ := e.rt.Place(def.Place)
		def.Dir = e.rt.Dir(cur)
	}
	if def.Dir == "" && def.Place == "" {
		return def, errors.New("give a project or a directory")
	}
	if strings.TrimSpace(def.Goal) == "" {
		return def, errors.New("give the goal")
	}
	return def, nil
}

// overlay copies what o sets onto def.
func overlay(def *Definition, o *Definition) {
	if o.Kind != "" {
		def.Kind = o.Kind
	}
	if o.Name != "" {
		def.Name, def.Builtin = o.Name, false // named for this start
	}
	if o.Lead.Agent != "" {
		def.Lead = o.Lead
	}
	if len(o.Workers) > 0 {
		def.Workers = o.Workers
	}
	if o.Place != "" {
		def.Place = o.Place
	}
	if o.Pipeline != nil {
		def.Pipeline = o.Pipeline
	}
	if o.Limits != (Limits{}) {
		def.Limits = o.Limits
	}
	if o.Mode != "" {
		def.Mode = o.Mode
	}
	if o.AutoApprove {
		def.AutoApprove = true
	}
	if o.Direct {
		def.Direct = true
	}
	if o.Worktree != nil {
		def.Worktree = o.Worktree
	}
	if o.Goal != "" {
		def.Goal = o.Goal
	}
	if o.Dir != "" {
		def.Dir = o.Dir
	}
	if o.Project != "" {
		def.Project = o.Project
	}
}

// Start starts a run.
func (e *Engine) Start(req StartRequest) (*Run, error) {
	if e.rt == nil {
		return nil, errors.New("workflow: no agent runtime")
	}
	def, err := e.resolve(req)
	if err != nil {
		return nil, err
	}
	now := e.clock.Now().UTC()
	// A saved workflow's name says what the run is; a built-in's ("Work
	// toward a goal") says less than the goal.
	saved := def.Name
	if def.Builtin {
		saved = ""
	}
	name := firstNonEmpty(def.Title, saved, firstLine(def.Goal, 60), def.Name, def.Kind)
	r := &Run{ID: newID("run_"), Workflow: firstNonEmpty(req.Workflow, def.ID), Kind: def.Kind, Name: name, Project: def.Project,
		Dir: def.Dir, Goal: def.Goal, Vars: req.Vars, Status: RunRunning, Rule: req.Rule, Chain: req.Chain, Event: req.Event,
		Def: def, Limits: def.Limits, Steps: []Step{}, Started: now, Updated: now}
	if b := def.Badge(); b != "" {
		r.Badges = append(r.Badges, b)
	}
	if r.Rule != "" {
		r.Badges = append(r.Badges, firstNonEmpty(req.RuleBadge, BadgeTrigger))
	}
	e.mu.Lock()
	closed := e.closed
	e.mu.Unlock()
	if closed {
		return nil, errors.New("workflow engine closed")
	}
	if err := e.db.putRun(r); err != nil {
		return nil, err
	}
	e.ev.publish(EvRun, r)
	e.launch(r)
	return e.Run(r.ID)
}

func (e *Engine) launch(r *Run) {
	ctx, cancel := context.WithCancel(e.ctx)
	ctl := &runCtl{run: r, cancel: cancel, stopped: make(chan struct{})}
	e.mu.Lock()
	if e.closed {
		// Close is waiting for the runs: this one stays paused and
		// resumes on the next start.
		e.mu.Unlock()
		cancel()
		r.Status, r.Reason = RunPaused, reasonShutdown
		_ = e.db.putRun(r)
		return
	}
	e.runs[r.ID] = ctl
	e.wg.Add(1)
	e.mu.Unlock()
	go func() {
		defer e.wg.Done()
		defer close(ctl.stopped)
		defer cancel()
		e.drive(ctx, ctl)
	}()
}

// ---- run control ----

// Run is a run as stored (with live changes).
func (e *Engine) Run(id string) (*Run, error) {
	e.mu.Lock()
	if c := e.runs[id]; c != nil {
		r := c.run.clone()
		e.mu.Unlock()
		e.asking(r)
		return r, nil
	}
	e.mu.Unlock()
	r, err := e.db.run(id)
	if err == nil {
		e.asking(r)
	}
	return r, err
}

// asking fills in what the agents of a run that is not over wait on.
func (e *Engine) asking(r *Run) {
	r.Asking = nil
	if r.finished() || e.rt == nil {
		return
	}
	r.Asking = e.rt.Asks(r.Team, r.sessions())
}

// Progress is each live run's place by team: a pipeline's stage of its
// stages, else its round (Iteration) of its round limit; a loop with no
// limit is left out. Under the engine's lock (TestProgressWhileRunning
// under -race), it reads the live runs in memory, no database (team.Hub.SetProgress; the
// snapshot's Task.Step/Of).
func (e *Engine) Progress() map[string][2]int {
	out := map[string][2]int{}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.runs {
		r := c.run
		if r == nil || r.Team == "" || r.finished() {
			continue
		}
		if p := r.Def.Pipeline; p != nil && len(p.Stages) > 0 {
			n := 0
			for _, s := range r.Steps {
				if s.Kind == "stage" {
					n++
				}
			}
			out[r.Team] = [2]int{min(n, len(p.Stages)), len(p.Stages)}
			continue
		}
		// A loop without a round limit has no "of": left out (the board
		// shows the lead's plan) rather than round n of 0.
		if of := r.Limits.MaxIterations; of > 0 {
			out[r.Team] = [2]int{min(r.Iteration, of), of}
		}
	}
	return out
}

// Runs is the run history, newest first.
func (e *Engine) Runs(f RunFilter) ([]*Run, error) {
	list, err := e.db.runs(f)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	for i, r := range list {
		if c := e.runs[r.ID]; c != nil {
			list[i] = c.run.clone()
		}
	}
	e.mu.Unlock()
	for _, r := range list {
		e.asking(r)
	}
	return list, nil
}

// Pause holds a run after its current step; now also cancels the step's
// turn (it is continued on resume).
func (e *Engine) Pause(id string, now bool) (*Run, error) {
	e.mu.Lock()
	c := e.runs[id]
	if c == nil {
		e.mu.Unlock()
		return nil, fmt.Errorf("run %s is not running", id)
	}
	c.pause = true
	if now {
		c.run.Interrupted = true
	}
	cur := current(c.run)
	e.mu.Unlock()
	if now {
		c.cancel()
		if cur != "" {
			e.rt.Cancel(context.Background(), cur)
		}
	}
	return e.Run(id)
}

func current(r *Run) string {
	for i := len(r.Steps) - 1; i >= 0; i-- {
		if r.Steps[i].Status == StepRunning {
			return r.Steps[i].Session
		}
	}
	return ""
}

// Resume continues a paused run (or one waiting on a limit, without
// raising it: use Answer for that).
func (e *Engine) Resume(id string) (*Run, error) {
	e.mu.Lock()
	if e.runs[id] != nil {
		e.mu.Unlock()
		return e.Run(id)
	}
	e.mu.Unlock()
	r, err := e.db.run(id)
	if err != nil {
		return nil, err
	}
	if r.finished() {
		return nil, fmt.Errorf("run %s has %s", id, r.Status)
	}
	if r.Approval != "" {
		e.resolvePending(r.Approval, "resumed")
		r.Approval = ""
	}
	r.Status, r.Reason = RunRunning, ""
	r.Updated = e.clock.Now().UTC()
	if err := e.db.putRun(r); err != nil {
		return nil, err
	}
	e.ev.publish(EvRun, r)
	e.launch(r)
	return e.Run(id)
}

// Stop ends a run: cancels its current turn and stops its sessions.
func (e *Engine) Stop(id string) (*Run, error) {
	e.mu.Lock()
	c := e.runs[id]
	if c != nil {
		c.stop = true
	}
	e.mu.Unlock()
	if c != nil {
		c.cancel()
		<-c.stopped
		return e.Run(id)
	}
	r, err := e.db.run(id)
	if err != nil {
		return nil, err
	}
	if r.finished() {
		return r, nil
	}
	if r.Approval != "" {
		e.resolvePending(r.Approval, "stop")
		r.Approval = ""
	}
	e.finish(r, RunStopped, "stopped")
	return r, nil
}

// finish ends a run that is not live (or from its driver).
func (e *Engine) finish(r *Run, status, reason string) {
	now := e.clock.Now().UTC()
	r.Status, r.Reason, r.Updated, r.Ended = status, reason, now, &now
	turn := current(r)
	// A step the run ended in the middle of ends with it.
	for i := range r.Steps {
		if s := &r.Steps[i]; s.Status == StepRunning {
			s.Status, s.Ended = StepFailed, &now
			if status == RunStopped {
				s.Status = StepStopped
			}
		}
	}
	// A run that ends stops its agents when it was stopped, or when nobody
	// started it (a rule: each run would leave its agents running). A run
	// the person started keeps its last agent for them to talk to. A run
	// that worked in a place does not stop the place (a stop ends its
	// turn), nor does a goal's (it stays with its agent, to go on).
	switch {
	case r.Def.Place != "":
		if status == RunStopped && turn != "" {
			e.rt.Cancel(context.Background(), turn)
		}
	case r.Kind == KindGoal && status != RunStopped:
	case status == RunStopped || r.Rule != "" || r.Schedule != "" || r.Trigger != "":
		for _, s := range r.sessions() {
			e.rt.Stop(context.Background(), s)
		}
	}
	_ = e.db.putRun(r)
	e.rt.Tag(r.Team, e.tag(r), "")
	e.ev.publish(EvRun, r)
}

func (e *Engine) tag(r *Run) Tag {
	return Tag{Run: r.ID, Kind: r.Kind, Badges: r.Badges, Workflow: r.Workflow, Rule: r.Rule, Schedule: r.Schedule, Trigger: r.Trigger,
		Iteration: r.Iteration, Status: r.Status}
}

// ---- driving a run ----

// LimitError says which limit a run hit.
type LimitError struct {
	Limit string  `json:"limit"` // iterations, duration, cost
	Used  float64 `json:"used"`  // iterations, seconds or USD
	Max   float64 `json:"max"`
}

func (l *LimitError) Error() string {
	switch l.Limit {
	case "duration":
		d := func(s float64) time.Duration { return (time.Duration(s) * time.Second).Round(time.Second) }
		return fmt.Sprintf("limit reached: duration (%s of %s)", d(l.Used), d(l.Max))
	case "cost":
		return fmt.Sprintf("limit reached: cost ($%.2f of $%.2f)", l.Used, l.Max)
	}
	return fmt.Sprintf("limit reached: %s (%g of %g)", l.Limit, l.Used, l.Max)
}

var errPaused = errors.New("paused")

// drive runs a run's runner and settles its status.
func (e *Engine) drive(ctx context.Context, c *runCtl) {
	e.mu.Lock()
	r := c.run
	lim, elapsed := r.Limits, r.Elapsed.D()
	e.mu.Unlock()
	start := e.clock.Now()
	var t Timer
	if lim.MaxDuration > 0 {
		left := lim.MaxDuration.D() - elapsed
		if left < 0 {
			left = 0
		}
		t = e.clock.AfterFunc(left, func() {
			e.mu.Lock()
			c.limit = "duration"
			c.run.Interrupted = true
			cur := current(c.run)
			e.mu.Unlock()
			c.cancel()
			if cur != "" {
				e.rt.Cancel(context.Background(), cur)
			}
		})
	}
	x := &job{e: e, c: c}
	err := x.runner()(ctx, x)
	if t != nil {
		t.Stop()
	}
	e.mu.Lock()
	r.Elapsed = Duration(elapsed + e.clock.Now().Sub(start))
	stop, pause, durLimit := c.stop, c.pause, c.limit
	closing := e.closed
	delete(e.runs, r.ID)
	e.mu.Unlock()
	r.Cost = e.rt.Cost(r.sessions())
	var le *LimitError
	switch {
	case stop:
		e.finish(r, RunStopped, "stopped")
	case err == nil:
		e.finish(r, RunDone, firstNonEmpty(x.reason, "done"))
	case errors.As(err, &le):
		e.raiseLimit(r, le)
	case durLimit != "":
		e.raiseLimit(r, &LimitError{Limit: "duration", Used: r.Elapsed.D().Seconds(), Max: lim.MaxDuration.D().Seconds()})
	case closing && ctx.Err() != nil:
		e.hold(r, RunPaused, reasonShutdown)
	case pause || errors.Is(err, errPaused):
		e.hold(r, RunPaused, "paused")
	default:
		e.log.Warn("workflow run failed", "run", r.ID, "err", err)
		e.finish(r, RunFailed, err.Error())
	}
}

// hold parks a run (paused or waiting).
func (e *Engine) hold(r *Run, status, reason string) {
	r.Status, r.Reason, r.Updated = status, reason, e.clock.Now().UTC()
	_ = e.db.putRun(r)
	e.rt.Tag(r.Team, e.tag(r), "")
	e.ev.publish(EvRun, r)
}

// update changes a live run under the lock, saves and publishes it.
func (e *Engine) update(c *runCtl, fn func(r *Run)) {
	e.mu.Lock()
	fn(c.run)
	c.run.Updated = e.clock.Now().UTC()
	snap := c.run.clone()
	e.mu.Unlock()
	_ = e.db.putRun(snap)
	e.ev.publish(EvRun, snap)
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

func firstLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > n {
		s = s[:n] + "…"
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
