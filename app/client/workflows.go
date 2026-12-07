package client

import (
	"context"
	"time"
)

// Workflows beyond starting a team (CONCEPTS.md §2.2): loops, implement +
// review loops, pipelines, schedules, event triggers and watches. The Hub
// runs them (internal/workflow, endpoints in docs/PLAN.md); the mock
// source has them all, and a source without them says ErrUnsupported.

// Workflow kinds. The first three start a team once, like CreateTask.
const (
	WorkflowSingle      = "single"
	WorkflowLeadWorkers = "lead_workers"
	WorkflowVersions    = "versions"
	WorkflowLoop        = "loop"     // the same goal round after round until a stop condition
	WorkflowReview      = "review"   // an implementer and a reviewer take turns until it passes
	WorkflowPipeline    = "pipeline" // stages in order, each with its agents
	WorkflowSchedule    = "schedule" // starts a workflow on a cron
	WorkflowTrigger     = "trigger"  // starts a workflow on an event
	WorkflowWatch       = "watch"    // a long-lived node watching a PR, CI run or deploy
)

// Workflows is what a source does beyond CreateTask: start any workflow,
// list the ones that keep going, pause, run now, disable.
type Workflows interface {
	StartWorkflow(ctx context.Context, spec WorkflowSpec) (*WorkflowInfo, error)
	Workflows(ctx context.Context) ([]WorkflowInfo, error)
	// Pause stops a schedule, trigger, watch or loop from starting new runs
	// (paused true) or lets it go on.
	Pause(ctx context.Context, id string, paused bool) error
	// RunNow starts a run at once, as if its time or event had come.
	RunNow(ctx context.Context, id string) error
	// Disable turns a workflow off for good (disabled true) or back on.
	Disable(ctx context.Context, id string, disabled bool) error
}

// WorkflowSpec is what the start page submits.
type WorkflowSpec struct {
	Kind        string       `json:"kind"` // Workflow* constants
	Title       string       `json:"title"`
	Prompt      string       `json:"prompt"`
	Images      []ImageInput `json:"images,omitempty"`
	ProjectPath string       `json:"project_path"`
	Branch      string       `json:"branch,omitempty"`
	Permission  string       `json:"permission"` // ask | auto-edit | full-auto
	// Members are the team: the lead (or the loop's agent, the
	// implementer) first; for review the reviewer second.
	Members []Member        `json:"members"`
	Limits  *WorkflowLimits `json:"limits,omitempty"`
	Loop    *LoopSpec       `json:"loop,omitempty"`
	Stages  []StageSpec     `json:"stages,omitempty"` // pipeline
	// Starts is the workflow each run of a schedule, trigger or watch
	// starts with Members (single, lead_workers, versions…; "" single).
	Starts  string `json:"starts,omitempty"`
	Cron    string `json:"cron,omitempty"` // schedule: five fields
	TZ      string `json:"tz,omitempty"`   // schedule: IANA zone, default the Hub's
	CatchUp bool   `json:"catch_up,omitempty"`
	// Missed is what a schedule does with runs missed while the Hub slept:
	// skip (default), once, all. CatchUp true means once.
	Missed  string       `json:"missed,omitempty"`
	Trigger *TriggerSpec `json:"trigger,omitempty"`
	Watch   *WatchSpec   `json:"watch,omitempty"`
}

// WorkflowLimits stop a workflow and ask (an approval of Kind "continue")
// when one is reached. Zero means no limit.
type WorkflowLimits struct {
	MaxRounds  int     `json:"max_rounds,omitempty"`
	MaxMinutes int     `json:"max_minutes,omitempty"`
	MaxCostUSD float64 `json:"max_cost_usd,omitempty"`
}

// LoopSpec is a loop's stop condition.
type LoopSpec struct {
	Until   string `json:"until"`             // tests | command | judge
	Command string `json:"command,omitempty"` // tests / command: done when it exits 0
	Goal    string `json:"goal,omitempty"`    // judge: what a judge agent checks
}

// StageSpec is one stage of a pipeline.
type StageSpec struct {
	Name    string   `json:"name"`
	Members []Member `json:"members"`
}

// TriggerSpec is the event that starts a trigger's runs.
type TriggerSpec struct {
	Source string `json:"source"`           // push | pr | ci_failed | file_change | webhook
	Filter string `json:"filter,omitempty"` // a branch, or a glob for file_change
}

// WatchSpec is what a watch follows and what it does on a change.
type WatchSpec struct {
	Target   string `json:"target"`    // pr | ci | deploy
	Ref      string `json:"ref"`       // a URL or an id
	OnChange string `json:"on_change"` // what the agent does when it changes
}

// WorkflowInfo is a workflow that keeps going: a schedule, trigger, watch,
// loop, review loop or pipeline, with its runs.
type WorkflowInfo struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	ProjectID string `json:"project_id"`
	// Badges are icon keys for the board: loop, schedule, trigger, watch.
	Badges []string `json:"badges,omitempty"`
	Title  string   `json:"title"`
	Starts string   `json:"starts,omitempty"`
	Status Status   `json:"status"` // running | idle (waiting for its time or event) | waiting | done | stopped
	// TaskID is the tree of its current run, if one runs.
	TaskID     string          `json:"task_id,omitempty"`
	Cron       string          `json:"cron,omitempty"`
	Trigger    *TriggerSpec    `json:"trigger,omitempty"`
	Watch      *WatchSpec      `json:"watch,omitempty"`
	Loop       *LoopSpec       `json:"loop,omitempty"`
	Limits     *WorkflowLimits `json:"limits,omitempty"`
	WebhookURL string          `json:"webhook_url,omitempty"` // trigger with source webhook
	// Round is a loop's or review loop's current round, from 1.
	Round    int           `json:"round,omitempty"`
	CostUSD  float64       `json:"cost_usd,omitempty"`
	NextRun  time.Time     `json:"next_run,omitzero"`
	Runs     []WorkflowRun `json:"runs,omitempty"` // newest first
	Paused   bool          `json:"paused,omitempty"`
	Disabled bool          `json:"disabled,omitempty"`
	Created  time.Time     `json:"created"`
}

// WorkflowRun is one run: one tree, or one round of a loop.
type WorkflowRun struct {
	ID      string    `json:"id"`
	TaskID  string    `json:"task_id,omitempty"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"`
	Status  Status    `json:"status"` // running | done | error | stopped
	Summary string    `json:"summary,omitempty"`
	CostUSD float64   `json:"cost_usd,omitempty"`
	Trigger string    `json:"trigger,omitempty"` // what started it: "cron", "manual", or the event
	Skipped bool      `json:"skipped,omitempty"` // missed while the Hub slept, not caught up
}

// LimitInfo is what a workflow_limit approval says: which limit of which
// run, how much is used and the cap. Continue raises the cap by as much
// again; stop ends the run.
type LimitInfo struct {
	Run     string  `json:"run"`
	RunName string  `json:"run_name,omitempty"`
	Kind    string  `json:"kind,omitempty"` // the workflow kind
	Limit   string  `json:"limit"`          // iterations | duration | cost
	Used    float64 `json:"used"`           // iterations, seconds or USD
	Max     float64 `json:"max"`
	Message string  `json:"message,omitempty"`
}

// WorkflowTag is what a workflow tree's team settings say ("workflow").
type WorkflowTag struct {
	Run       string   `json:"run"`
	Kind      string   `json:"kind"`
	Badges    []string `json:"badges,omitempty"`
	Workflow  string   `json:"workflow,omitempty"`
	Schedule  string   `json:"schedule,omitempty"`
	Trigger   string   `json:"trigger,omitempty"`
	Iteration int      `json:"iteration,omitempty"`
	Status    string   `json:"status,omitempty"`
}

// BadgesFor are a workflow kind's badge keys, as the Hub computes them.
func BadgesFor(kind string, scheduled, triggered bool) []string {
	var b []string
	switch kind {
	case WorkflowLoop, WorkflowReview:
		b = append(b, "loop")
	case WorkflowWatch:
		b = append(b, "watch")
	}
	if scheduled || kind == WorkflowSchedule {
		b = append(b, "schedule")
	}
	if triggered || kind == WorkflowTrigger {
		b = append(b, "trigger")
	}
	return b
}
