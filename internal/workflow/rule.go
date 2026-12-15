package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"paddock/internal/store"
	"paddock/internal/team"
)

// A rule is what starts work by itself: WHEN something happens → WHERE
// (a place, or a new team of a shape in a folder) → WHAT (a task, a goal,
// a hand-off of the result). It is the one object for what used to be
// schedules, event triggers and watches. Rules run only on the Hub: the
// scheduler (scheduler.go) fires schedule rules, one watcher per event
// rule (triggers.go, watch.go) the others, and a webhook rule is fired by
// POST /v1/hooks/{id}. Each firing starts a run (engine.go) tagged with
// the rule's id, so its runs are its history.

// WHEN kinds.
const (
	WhenSchedule  = "schedule"            // a cron expression in a time zone
	WhenGit       = "git"                 // new commits on a branch (a commit here, a push received, a fetch)
	WhenGitHub    = "github"              // a pull request opened / CI failed on GitHub (Events)
	WhenFiles     = "files"               // files changed
	WhenWebhook   = "webhook"             // POST /v1/hooks/{id} with the rule's token
	WhenWatch     = "watch"               // a watched PR / CI / deploy changed (Source), until it ends
	WhenDone      = "done"                // a place finished its work
	WhenIdleQuota = "idle_expiring_quota" // a periodic subscription has expiring unused quota
	WhenDeadline  = "deadline"            // deliver before a deadline (scheduled event)
)

// WhenKinds lists the WHEN kinds.
var WhenKinds = []string{WhenSchedule, WhenGit, WhenGitHub, WhenFiles, WhenWebhook, WhenWatch, WhenDone, WhenIdleQuota, WhenDeadline}

// GitHub events of a github rule.
const (
	GHPROpened = "pr_opened"
	GHCIFailed = "ci_failed"
)

// WHAT kinds.
const (
	DoTask    = "task"    // start a task with Text (a new team, or a message to the place)
	DoGoal    = "goal"    // set Text as the goal (a new agent's, or the place's)
	DoHandoff = "handoff" // hand what happened (the finished place's result) to the place, with Text
	DoReview  = "review"  // have the place's changes reviewed (internal/team's review: one action)
)

// DoKinds lists the WHAT kinds.
var DoKinds = []string{DoTask, DoGoal, DoHandoff, DoReview}

// Missed-run policies: what a schedule does about runs that fell due
// while the machine slept or agentd was not running.
const (
	MissedSkip = "skip" // drop them; run at the next time (default)
	MissedOnce = "once" // one catch-up run now
	MissedAll  = "all"  // one run per missed time (at most 5)
)

// When is what fires a rule.
type When struct {
	Kind string `json:"kind"`

	// schedule: a cron expression (five fields or @daily…), its IANA time
	// zone (default the machine's), and what to do about runs missed
	// while asleep (skip, once, all).
	Cron   string `json:"cron,omitempty"`
	TZ     string `json:"tz,omitempty"`
	Missed string `json:"missed,omitempty"`

	// git: the branch (or a full ref such as refs/remotes/origin/main;
	// default the checkout's current branch). github: the branch of
	// ci_failed (default any).
	Branch string `json:"branch,omitempty"`
	// github and watch: owner/name (default from the origin remote).
	Repo string `json:"repo,omitempty"`
	// github: pr_opened, ci_failed (default both).
	Events []string `json:"events,omitempty"`
	// github: poll interval (default 5m, at least 1m); watch: check
	// interval (default 60s, at least 30s).
	Interval Duration `json:"interval,omitempty"`

	// files: directories under the folder (default all of it, without
	// .git, node_modules and hidden directories), globs a changed path
	// must match (default any; "**" spans directories), the quiet time
	// before firing (default 2s).
	Dirs     []string `json:"dirs,omitempty"`
	Patterns []string `json:"patterns,omitempty"`
	Debounce Duration `json:"debounce,omitempty"`

	// webhook: the token callers give (made with the rule).
	Token string `json:"token,omitempty"`

	// watch: pr (a pull request: CI failing or changes requested, until
	// merged or closed), ci (a ref's checks failing, until they pass) or
	// deploy (a command failing, until it exits 0 or prints Until).
	Source  string `json:"source,omitempty"`
	PR      int    `json:"pr,omitempty"`
	Ref     string `json:"ref,omitempty"`
	Command string `json:"command,omitempty"`
	Until   string `json:"until,omitempty"`

	// done: the place (a session) whose finished work fires the rule.
	Place string `json:"place,omitempty"`

	// idle_expiring_quota: optional provider filter and thresholds for
	// opportunistic work when a periodic subscription nears reset with
	// substantial quota remaining.
	Provider     string  `json:"provider,omitempty"`
	MinRemaining float64 `json:"min_remaining,omitempty"` // default 35 (%)
	MaxHours     float64 `json:"max_hours,omitempty"`     // default 4 (hours)

	// deadline: deliver-by-deadline commitment.
	Deadline      time.Time `json:"deadline_at,omitzero"`
	BufferMinutes int       `json:"buffer_minutes,omitempty"` // default 60
	EventID       string    `json:"event_id,omitempty"`
	StartPolicy   string    `json:"start_policy,omitempty"` // now | when_quota | before_deadline

	// Overlap: "skip" (default) starts no run while the rule's last run
	// is still going (a watch tries the event again on its next check);
	// "allow" does. Cooldown is the least time between two runs.
	Overlap  string   `json:"overlap,omitempty"`
	Cooldown Duration `json:"cooldown,omitempty"`
}

// Where is where a rule's work happens: an existing place, or a new team
// each time.
type Where struct {
	// Place is a place's session: the work goes to whoever has the place
	// now (hand-offs are followed).
	Place string `json:"place,omitempty"`
	// A new team each time: Workflow is its shape (single, lead_workers,
	// versions, review, pipeline or a saved workflow's id; default
	// single), Definition its members and settings, Project or Dir the
	// folder.
	Workflow   string      `json:"workflow,omitempty"`
	Definition *Definition `json:"definition,omitempty"`
	Project    string      `json:"project,omitempty"`
	Dir        string      `json:"dir,omitempty"`
}

// What is the work a rule starts.
type What struct {
	Do string `json:"do"`
	// Text is the task, the goal or the note that goes with a hand-off (a
	// template: {{event}}, {{event.summary}}, {{scheduled_for}} and Vars).
	Text   string            `json:"text,omitempty"`
	Vars   map[string]string `json:"vars,omitempty"`
	Limits *Limits           `json:"limits,omitempty"`
	// Review is what a review looks at and who reviews (review): the
	// same WHAT and WHO as the review sheet. Unset: the uncommitted
	// changes, by the place itself. Text goes to the reviewer as a note.
	Review *team.ReviewRequest `json:"review,omitempty"`
}

// AutoRule is an automation rule (自动规则): WHEN → WHERE → WHAT, with
// what it has done. Not an approval rule (internal/approvalrule).
type AutoRule struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	When  When   `json:"when"`
	Where Where  `json:"where"`
	What  What   `json:"what"`
	// Disabled rules do not fire (Run now still runs them).
	Disabled bool `json:"disabled,omitempty"`
	// Ended says why a rule turned itself off: a watched PR merged, CI
	// passed, the deploy succeeded.
	Ended string `json:"ended,omitempty"`

	NextRun   *time.Time `json:"next_run,omitempty"` // schedule
	LastRun   *time.Time `json:"last_run,omitempty"`
	LastRunID string     `json:"last_run_id,omitempty"`
	LastError string     `json:"last_error,omitempty"`
	Runs      int        `json:"runs"`
	Skipped   int        `json:"skipped,omitempty"` // firings that started nothing (missed, overlapping)
	// State is the watcher's own (git: the ref's sha; github, watch: what
	// it has seen).
	State   json.RawMessage `json:"state,omitempty"`
	Created time.Time       `json:"created"`
	Updated time.Time       `json:"updated"`
}

func (r *AutoRule) cron() (*Cron, error) { return ParseCron(r.When.Cron, r.When.TZ) }

// badge is the board badge of the runs it starts.
func (r *AutoRule) badge() string {
	switch r.When.Kind {
	case WhenSchedule:
		return BadgeSchedule
	case WhenWatch:
		return BadgeWatch
	}
	return BadgeTrigger
}

// validate checks a rule and fills defaults.
func (r *AutoRule) validate() error {
	w := &r.When
	switch w.Kind {
	case WhenSchedule:
		if strings.TrimSpace(w.Cron) == "" {
			return errors.New("give a cron expression")
		}
		if _, err := r.cron(); err != nil {
			return err
		}
		switch w.Missed {
		case "", MissedSkip, MissedOnce, MissedAll:
		case "catchup", "catch-up", "catch_up":
			w.Missed = MissedOnce
		default:
			return fmt.Errorf("missed must be skip, once or all")
		}
	case WhenGit, WhenWebhook:
	case WhenFiles:
		if w.Debounce.D() == 0 {
			w.Debounce = Duration(2 * time.Second)
		}
	case WhenGitHub:
		if len(w.Events) == 0 {
			w.Events = []string{GHPROpened, GHCIFailed}
		}
		for _, ev := range w.Events {
			if ev != GHPROpened && ev != GHCIFailed {
				return fmt.Errorf("github events are %s and %s", GHPROpened, GHCIFailed)
			}
		}
		if w.Interval.D() == 0 {
			w.Interval = Duration(5 * time.Minute)
		}
		w.Interval = Duration(max(w.Interval.D(), time.Minute))
	case WhenWatch:
		switch w.Source {
		case WatchPR:
			if w.PR <= 0 {
				return errors.New("watch: give the pull request number")
			}
		case WatchCI:
			if w.Ref == "" {
				return errors.New("watch: give the ref (branch or sha) whose checks to watch")
			}
		case WatchDeploy:
			if strings.TrimSpace(w.Command) == "" {
				return errors.New("watch: give the command that checks the deploy")
			}
		default:
			return fmt.Errorf("watch: unknown source %q (pr, ci, deploy)", w.Source)
		}
		if w.Interval.D() == 0 {
			w.Interval = Duration(time.Minute)
		}
		w.Interval = Duration(max(w.Interval.D(), 30*time.Second))
	case WhenDone:
		if strings.TrimSpace(w.Place) == "" {
			return errors.New("give the place whose finished work starts the rule")
		}
		// Another agent may review a place's finished work; anything
		// else going back to the place itself would start it again.
		if w.Place == r.Where.Place && !(r.What.Do == DoReview && !r.reviewBy().Self) {
			return errors.New("a place's finished work cannot go back to the same place")
		}
	case WhenIdleQuota:
		if w.MinRemaining <= 0 {
			w.MinRemaining = 35
		}
		if w.MinRemaining > 100 {
			return errors.New("idle_expiring_quota: min_remaining must be <= 100")
		}
		if w.MaxHours <= 0 {
			w.MaxHours = 4
		}
		if w.Interval.D() == 0 {
			w.Interval = Duration(5 * time.Minute)
		}
		w.Interval = Duration(max(w.Interval.D(), 30*time.Second))
	case WhenDeadline:
		if w.Deadline.IsZero() {
			return errors.New("deadline: give deadline_at")
		}
		if w.BufferMinutes <= 0 {
			w.BufferMinutes = 60
		}
		if w.StartPolicy == "" {
			w.StartPolicy = "before_deadline"
		}
		switch w.StartPolicy {
		case "now", "when_quota", "before_deadline":
		default:
			return fmt.Errorf("deadline: unknown start_policy %q (now, when_quota, before_deadline)", w.StartPolicy)
		}
		if w.Interval.D() == 0 {
			w.Interval = Duration(time.Minute)
		}
		w.Interval = Duration(max(w.Interval.D(), 15*time.Second))
	case "":
		return fmt.Errorf("say when the rule starts (%s)", strings.Join(WhenKinds, ", "))
	default:
		return fmt.Errorf("unknown WHEN %q (%s)", w.Kind, strings.Join(WhenKinds, ", "))
	}
	switch w.Overlap {
	case "", "skip", "allow":
	default:
		return errors.New("overlap must be skip or allow")
	}
	if r.What.Do == "" {
		r.What.Do = DoTask
	}
	switch r.What.Do {
	case DoTask, DoGoal:
	case DoHandoff, DoReview:
		if r.Where.Place == "" {
			return fmt.Errorf("%s: say which place it goes to", r.What.Do)
		}
		if rv := r.What.Review; r.What.Do == DoReview && rv != nil && rv.What == team.ReviewCommit && strings.TrimSpace(rv.Commit) == "" {
			return errors.New("review: which commit?")
		}
	default:
		return fmt.Errorf("unknown WHAT %q (%s)", r.What.Do, strings.Join(DoKinds, ", "))
	}
	if r.What.Do != DoReview && strings.TrimSpace(r.What.Text) == "" && r.What.Do != DoHandoff {
		return errors.New("say what to do: the task or the goal")
	}
	if r.Where.Place == "" {
		if r.Where.Dir == "" && r.Where.Project == "" && !(w.Kind == WhenGitHub && w.Repo != "") && w.Kind != WhenWebhook {
			return errors.New("give a folder (or a project) or a place")
		}
		if r.Where.Workflow == "" && r.Where.Definition == nil {
			r.Where.Workflow = KindSingle
		}
		if d := r.Where.Definition; d != nil {
			chk := *d
			if chk.Kind == "" {
				chk.Kind = firstNonEmpty(r.Where.Workflow, KindSingle)
			}
			if err := chk.Validate(); err != nil {
				return err
			}
		}
	}
	return nil
}

// describe is the rule's WHEN in a few words, for its default name.
func (w When) describe() string {
	switch w.Kind {
	case WhenSchedule:
		return w.Cron
	case WhenGitHub:
		return strings.Join(w.Events, ", ")
	case WhenWatch:
		switch w.Source {
		case WatchPR:
			return fmt.Sprintf("PR #%d", w.PR)
		case WatchCI:
			return "CI " + w.Ref
		}
		return "deploy"
	case WhenDone:
		return "place done"
	case WhenIdleQuota:
		if w.Provider != "" {
			return "expiring quota (" + w.Provider + ")"
		}
		return "expiring quota"
	case WhenDeadline:
		return "before " + w.Deadline.Format("2006-01-02 15:04")
	}
	return w.Kind
}

// ---- firing ----

// start makes the start request of a firing for event.
func (r *AutoRule) start(event map[string]any, now time.Time) StartRequest {
	vars := map[string]string{}
	if r.When.Kind == WhenSchedule {
		vars["scheduled_for"] = now.UTC().Format(time.RFC3339)
	}
	for k, v := range r.What.Vars {
		vars[k] = v
	}
	var evb json.RawMessage
	if event != nil {
		event["rule"] = r.ID
		evb, _ = json.Marshal(event)
		for k, v := range event {
			if s, ok := v.(string); ok {
				vars["event."+k] = s
			}
		}
	}
	text := r.What.Text
	if r.What.Do == DoHandoff {
		// The place gets what the finished place (or the event) handed
		// over, then the note.
		res := "{{event}}"
		if s, ok := event["summary"].(string); ok && s != "" {
			res = s
		}
		from := "What happened"
		if n, ok := event["name"].(string); ok && n != "" {
			from = n + " finished its work. Its result"
		} else if event["kind"] == WhenDone {
			from = "A place finished its work. Its result"
		}
		h := from + ":\n" + res
		if strings.TrimSpace(text) != "" {
			h += "\n\n" + text
		}
		text = h
	} else if r.When.Kind != WhenSchedule && event != nil && event["kind"] != "manual" && strings.TrimSpace(text) != "" && !strings.Contains(text, "{{event") {
		// The agent is told what fired it (the changed files, the new
		// commit, the webhook's payload), unless the text places it.
		text += "\n\nWhat started this (a " + r.When.Kind + " rule): "
		if s, _ := event["summary"].(string); s != "" {
			text += "{{event.summary}}\n\nDetails: "
		}
		text += "{{event}}"
	}
	req := StartRequest{Goal: text, Title: r.Name, Vars: vars, Limits: r.What.Limits, Rule: r.ID, RuleBadge: r.badge(), Event: evb}
	if r.Where.Place != "" {
		kind := KindPlace
		if r.What.Do == DoGoal {
			kind = KindGoal
		}
		req.Definition = &Definition{Kind: kind, Place: r.Where.Place}
		return req
	}
	req.Workflow, req.Definition, req.Project, req.Dir = r.Where.Workflow, r.Where.Definition, r.Where.Project, r.Where.Dir
	if r.What.Do == DoGoal {
		// A new agent with the goal set: the shape's lead.
		d := Definition{Kind: KindGoal}
		if r.Where.Definition != nil {
			d.Lead, d.Mode, d.AutoApprove, d.Direct, d.Worktree = r.Where.Definition.Lead, r.Where.Definition.Mode, r.Where.Definition.AutoApprove, r.Where.Definition.Direct, r.Where.Definition.Worktree
		}
		req.Workflow, req.Definition = "", &d
	}
	return req
}

// errOverlap: the rule's last run is still going.
// maxChain is how many rules one piece of work may pass through when a
// rule comes round again (A done → B, B done → A, A done → B: then no
// more).
const maxChain = 3

// ErrLoop: the rule's own work came back to it through other rules.
var ErrLoop = errors.New("stopped a loop: the work went round these rules 3 times")

type errOverlap struct{ run string }

func (e errOverlap) Error() string { return fmt.Sprintf("its last run %s is still going", e.run) }

// fireLocked starts the rule's work for event (nil: a scheduled time).
// The caller holds e.rulesMu and saves r. An overlapping or cooling-down
// firing starts nothing and says so. chain is the rules that led to the
// event (a done rule's: the rules whose runs gave the place its work); a
// rule already in a chain of maxChain does not fire again (two rules
// handing work to each other stop).
func (e *Engine) fireLocked(r *AutoRule, event map[string]any, manual bool, chain []string) (*Run, error) {
	now := e.clock.Now()
	if slices.Contains(chain, r.ID) && len(chain) >= maxChain {
		r.Skipped++
		r.LastError = ErrLoop.Error()
		return nil, ErrLoop
	}
	if !manual {
		if r.When.Cooldown > 0 && r.LastRun != nil && now.Sub(*r.LastRun) < r.When.Cooldown.D() {
			r.Skipped++
			return nil, errors.New("cooling down")
		}
		if r.When.Overlap != "allow" && r.LastRunID != "" {
			if last, err := e.Run(r.LastRunID); err == nil && !last.finished() {
				r.Skipped++
				return nil, errOverlap{last.ID}
			}
		}
	}
	if r.Where.Place != "" {
		// An agent that is there: gone fails the firing (never a new
		// agent instead); archived comes back.
		if _, _, err := e.target(e.ctx, r.Where.Place); err != nil {
			r.LastError = err.Error()
			if errors.Is(err, store.ErrTargetGone) {
				r.LastError = store.ErrTargetGone.Error()
			}
			return nil, err
		}
	}
	if r.What.Do == DoReview {
		cur, _ := e.rt.Place(r.Where.Place)
		if err := e.rt.Review(e.ctx, cur, r.review(event)); err != nil {
			r.LastError = "review: " + err.Error()
			return nil, err
		}
		t := now.UTC()
		r.LastRun, r.LastError = &t, ""
		r.Runs++
		return nil, nil
	}
	if event == nil && manual {
		event = map[string]any{"kind": "manual"}
	}
	req := r.start(event, now)
	req.Chain = append(slices.Clone(chain), r.ID)
	if manual {
		req.Vars["manual"] = "true"
	}
	run, err := e.Start(req)
	if err != nil {
		r.LastError = err.Error()
		return nil, err
	}
	t := now.UTC()
	r.LastRun, r.LastRunID, r.LastError = &t, run.ID, ""
	r.Runs++
	return run, nil
}

// fire fires a stored rule for an event (a watcher's, a webhook's, Run
// now's) and saves what it did.
func (e *Engine) fire(id string, event map[string]any, manual bool, chain []string) (*Run, error) {
	e.rulesMu.Lock()
	defer e.rulesMu.Unlock()
	r, err := e.RuleByID(id)
	if err != nil {
		return nil, err
	}
	if r.Disabled && !manual {
		return nil, errors.New("the rule is off")
	}
	run, ferr := e.fireLocked(&r, event, manual, chain)
	e.log.Debug("rule fired", "rule", r.ID, "when", r.When.Kind, "manual", manual, "started", run != nil, "err", ferr)
	r.Updated = e.clock.Now().UTC()
	if err := e.db.putJSON("rules", r.ID, r, r.Created); err != nil {
		return run, err
	}
	e.ev.publish(EvRule, r)
	return run, ferr
}

// update changes a stored rule.
func (e *Engine) updateRule(id string, fn func(r *AutoRule)) (AutoRule, error) {
	e.rulesMu.Lock()
	defer e.rulesMu.Unlock()
	var r AutoRule
	if err := e.db.getJSON("rules", id, &r); err != nil {
		return r, err
	}
	fn(&r)
	r.Updated = e.clock.Now().UTC()
	if err := e.db.putJSON("rules", r.ID, r, r.Created); err != nil {
		return r, err
	}
	e.ev.publish(EvRule, r)
	return r, nil
}

// ---- the review action ----

// reviewBy is who reviews: the rule's choice, else the place itself.
func (r *AutoRule) reviewBy() team.ReviewBy {
	if rv := r.What.Review; rv != nil && rv.By != (team.ReviewBy{}) {
		return rv.By
	}
	return team.ReviewBy{Self: true}
}

// review is the review a firing asks for: the rule's WHAT and WHO, with
// its text and what fired it as the note to the reviewer.
func (r *AutoRule) review(event map[string]any) team.ReviewRequest {
	var req team.ReviewRequest
	if r.What.Review != nil {
		req = *r.What.Review
	}
	req.By = r.reviewBy()
	note := strings.TrimSpace(r.What.Text)
	if s, _ := event["summary"].(string); s != "" && event["kind"] != "manual" {
		if note != "" {
			note += "\n\n"
		}
		note += "What started this review (a " + r.When.Kind + " rule): " + s
	}
	req.Note = note
	return req
}

// ---- the rules API ----

// Rules lists the rules, oldest first.
func (e *Engine) Rules() ([]AutoRule, error) { return listJSON[AutoRule](e.db, "rules") }

// RuleByID finds a rule.
func (e *Engine) RuleByID(id string) (AutoRule, error) {
	var r AutoRule
	return r, e.db.getJSON("rules", id, &r)
}

// SaveRule creates (no id) or replaces a rule and (re)starts what fires
// it.
func (e *Engine) SaveRule(r AutoRule) (AutoRule, error) {
	if err := r.validate(); err != nil {
		return r, err
	}
	now := e.clock.Now()
	e.rulesMu.Lock()
	if r.ID == "" {
		r.ID = newID("rul_")
		r.Created = now.UTC()
	} else if old, err := e.RuleByID(r.ID); err == nil {
		r.Created, r.LastRun, r.LastRunID, r.LastError, r.Runs, r.Skipped = old.Created, old.LastRun, old.LastRunID, old.LastError, old.Runs, old.Skipped
		if r.When.Token == "" {
			r.When.Token = old.When.Token
		}
		if len(r.State) == 0 && r.When.Kind == old.When.Kind && r.When.Branch == old.When.Branch && r.When.Repo == old.When.Repo &&
			r.When.Source == old.When.Source && r.When.PR == old.When.PR && r.When.Ref == old.When.Ref {
			r.State = old.State
		}
	} else {
		r.Created = now.UTC()
	}
	if r.When.Kind == WhenWebhook && r.When.Token == "" {
		r.When.Token = newID("") + newID("")
	}
	if r.Name == "" {
		r.Name = firstNonEmpty(firstLine(r.What.Text, 50), r.What.Do) + " (" + r.When.describe() + ")"
	}
	r.NextRun = nil
	if r.When.Kind == WhenSchedule {
		c, _ := r.cron()
		n := c.Next(now)
		r.NextRun = &n
	}
	r.Updated = now.UTC()
	err := e.db.putJSON("rules", r.ID, r, r.Created)
	e.rulesMu.Unlock()
	if err != nil {
		return r, err
	}
	e.ev.publish(EvRule, r)
	e.sched.kick()
	e.trig.restart(r)
	return r, nil
}

// SetRuleEnabled turns a rule on or off. Turning a rule that ended (its
// PR merged) on again starts it over.
func (e *Engine) SetRuleEnabled(id string, on bool) (AutoRule, error) {
	r, err := e.RuleByID(id)
	if err != nil {
		return r, err
	}
	r.Disabled = !on
	if on {
		r.Ended = ""
	}
	return e.SaveRule(r)
}

// DeleteRule removes a rule and stops what fires it (its runs stay in
// the history).
func (e *Engine) DeleteRule(id string) error {
	e.trig.stop(id)
	e.rulesMu.Lock()
	err := e.db.deleteRow("rules", id)
	e.rulesMu.Unlock()
	if err != nil {
		return err
	}
	e.ev.publish(EvDeleted, map[string]string{"kind": "rule", "id": id})
	e.sched.kick()
	return nil
}

// RunRule runs a rule now, as if its time or event had come (whether it
// is on or not; a schedule keeps its timetable).
func (e *Engine) RunRule(id string, event map[string]any) (*Run, error) {
	return e.fire(id, event, true, nil)
}

// RuleRuns are a rule's runs, newest first.
func (e *Engine) RuleRuns(id string, limit int) ([]*Run, error) {
	return e.Runs(RunFilter{Rule: id, Limit: limit})
}
