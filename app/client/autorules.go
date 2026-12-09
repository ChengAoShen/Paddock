package client

import (
	"context"
	"encoding/json"
	"time"
)

// Automatic rules (自动规则): what starts work by itself. One rule is
// WHEN something happens → WHERE (a place, or a new team of a shape in a
// folder) → WHAT (a task, a goal, a hand-off of the result). The Hub runs
// them (internal/workflow rule.go, /v1/workflows/rules); they are called
// AutoRule here because Rule is an approval rule.

// AutoRules is a source's rules.
type AutoRules interface {
	AutoRules(ctx context.Context) ([]AutoRule, error)
	// SaveAutoRule creates (no ID) or replaces a rule.
	SaveAutoRule(ctx context.Context, r AutoRule) (*AutoRule, error)
	DeleteAutoRule(ctx context.Context, id string) error
	// RunAutoRule runs a rule now, as if its time or event had come.
	RunAutoRule(ctx context.Context, id string) error
	EnableAutoRule(ctx context.Context, id string, on bool) error
	// AutoRuleRuns are a rule's runs, newest first; for "" the recent runs
	// of every rule (and of pipelines, which hand over by themselves).
	AutoRuleRuns(ctx context.Context, id string) ([]AutoRuleRun, error)
}

// WHEN kinds.
const (
	WhenSchedule = "schedule"
	WhenGit      = "git"     // new commits on a branch
	WhenGitHub   = "github"  // a PR opened, CI failed (Events)
	WhenFiles    = "files"   // files changed
	WhenWebhook  = "webhook" // a call to the rule's URL
	WhenWatch    = "watch"   // a PR / CI / deploy changed (Source), until it ends
	WhenDone     = "done"    // a place finished its work
)

// WHAT kinds.
const (
	DoTask    = "task"
	DoGoal    = "goal"
	DoHandoff = "handoff"
	DoReview  = "review" // the place's changes reviewed (What.Review: what and who)
)

// AutoWhen is what fires a rule (the Hub's JSON).
type AutoWhen struct {
	Kind     string   `json:"kind"`
	Cron     string   `json:"cron,omitempty"`
	TZ       string   `json:"tz,omitempty"`
	Missed   string   `json:"missed,omitempty"`
	Branch   string   `json:"branch,omitempty"`
	Repo     string   `json:"repo,omitempty"`
	Events   []string `json:"events,omitempty"` // github: pr_opened, ci_failed
	Interval string   `json:"interval,omitempty"`
	Dirs     []string `json:"dirs,omitempty"`
	Patterns []string `json:"patterns,omitempty"`
	Debounce string   `json:"debounce,omitempty"`
	Token    string   `json:"token,omitempty"`  // webhook
	Source   string   `json:"source,omitempty"` // watch: pr | ci | deploy
	PR       int      `json:"pr,omitempty"`
	Ref      string   `json:"ref,omitempty"`
	Command  string   `json:"command,omitempty"`
	Until    string   `json:"until,omitempty"`
	Place    string   `json:"place,omitempty"` // done: the place's agent id
}

// AutoWhere is where a rule's work happens: Place (an agent: whoever has
// its place now), or a new team each time.
type AutoWhere struct {
	Place string `json:"place,omitempty"`
	// A new team: its shape (single, lead_workers, versions; review,
	// pipeline or a saved workflow when set elsewhere), folder and
	// members (the lead first).
	Shape      string   `json:"shape,omitempty"`
	Dir        string   `json:"dir,omitempty"`
	Members    []Member `json:"members,omitempty"`
	Permission string   `json:"permission,omitempty"` // ask | auto-edit | full-auto
	// def is the Hub's definition as read, sent back as it was when the
	// shape and members did not change (it may say more than they do).
	def json.RawMessage
}

// AutoWhat is the work.
type AutoWhat struct {
	Do   string `json:"do"`
	Text string `json:"text,omitempty"`
	// Review is what a review looks at and who reviews (the review
	// sheet's choices; nil: the uncommitted changes, by the agent itself).
	Review *ReviewInput `json:"review,omitempty"`
}

// AutoRule is one rule and what it has done.
type AutoRule struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	When     AutoWhen  `json:"when"`
	Where    AutoWhere `json:"where"`
	What     AutoWhat  `json:"what"`
	Disabled bool      `json:"disabled,omitempty"`
	// Ended says why it turned itself off (a watched PR merged).
	Ended     string    `json:"ended,omitempty"`
	NextRun   time.Time `json:"next_run,omitzero"`
	LastRun   time.Time `json:"last_run,omitzero"`
	LastRunID string    `json:"last_run_id,omitempty"`
	LastError string    `json:"last_error,omitempty"`
	Runs      int       `json:"runs"`
	// LastStatus is how its last run went (running, done, error…).
	LastStatus Status    `json:"last_status,omitempty"`
	Created    time.Time `json:"created,omitzero"`
}

// AutoRuleRun is one run a rule (or a pipeline) started.
type AutoRuleRun struct {
	ID       string    `json:"id"`
	Rule     string    `json:"rule,omitempty"`
	RuleName string    `json:"rule_name,omitempty"`
	Kind     string    `json:"kind,omitempty"` // the workflow it ran (single, goal, place, pipeline…)
	TaskID   string    `json:"task_id,omitempty"`
	Session  string    `json:"session,omitempty"` // the conversation it started or spoke to
	Status   Status    `json:"status"`
	Summary  string    `json:"summary,omitempty"`
	Started  time.Time `json:"started"`
	Ended    time.Time `json:"ended,omitzero"`
}
