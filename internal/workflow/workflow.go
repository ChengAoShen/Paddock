// Package workflow is Paddock's workflow engine (docs/CONCEPTS.md §2.2,
// docs/PLAN.md §11): every workflow is a shape of agent tree planted in a
// project's forest.
//
//   - Definitions: the team templates (single, lead_workers, versions,
//     delegated to internal/team), loop until done, implement + review
//     loop, pipeline, watch, and saved custom templates of any of them.
//   - Runs: each start grows one new tree (a team in the store) and is
//     recorded with its steps (iterations, rounds, stages, events), cost
//     and status; runs pause, resume and stop, and survive agentd restarts
//     (they come back paused).
//   - Limits: iterations / rounds, duration and cost; hitting one pauses
//     the run and raises an approval item asking whether to continue.
//   - Schedules: cron expressions with a time zone, a single timer for the
//     next due run, catch-up or skip for runs missed while asleep.
//   - Triggers: git refs (fsnotify on the repository's refs), file
//     changes (fsnotify with debounce), GitHub pull requests / failed CI
//     (conditional requests with ETags at a low rate), webhooks.
//   - HTTP routes on agentd's API and an event stream for the board.
//
// Engine is the entry point; it runs agents through a Runtime (HubRuntime
// over agentd + the team layer).
package workflow

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentd"
)

// Workflow kinds.
const (
	KindSingle   = "single"       // one agent (team template)
	KindLead     = "lead_workers" // a lead delegating to workers (team template)
	KindVersions = "versions"     // N versions, the lead picks (team template)
	KindLoop     = "loop"         // loop until done
	KindReview   = "review"       // implement + review loop
	KindPipeline = "pipeline"     // ordered stages with handoffs
	KindWatch    = "watch"        // a long-lived node watching a PR / CI / deploy
)

// Kinds lists every kind, in the order the UI offers them.
var Kinds = []string{KindSingle, KindLead, KindVersions, KindLoop, KindReview, KindPipeline, KindWatch}

// Badges mark workflows on the board. They are semantic icon keys (no
// glyphs): the client maps each to an icon of its own icon set.
const (
	BadgeLoop     = "loop"     // loop until done, implement + review
	BadgeSchedule = "schedule" // started by a schedule
	BadgeTrigger  = "trigger"  // started by a trigger
	BadgeWatch    = "watch"    // a watch workflow
)

// Badges is a run's badge keys, in order (JSON: ["loop","schedule"]).
type Badges []string

// Has reports whether key is among them.
func (b Badges) Has(key string) bool { return slices.Contains(b, key) }

// UnmarshalJSON also takes the string form early versions stored (and
// drops it: badges are recomputed for new runs).
func (b *Badges) UnmarshalJSON(d []byte) error {
	if len(d) > 0 && d[0] == '"' {
		*b = nil
		return nil
	}
	return json.Unmarshal(d, (*[]string)(b))
}

// Member picks an agent program and model.
type Member struct {
	Agent  string `json:"agent"`
	Model  string `json:"model,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Name   string `json:"name,omitempty"`
	Role   string `json:"role,omitempty"`
	Device string `json:"device,omitempty"`
	Dir    string `json:"dir,omitempty"`
}

// Duration is a time.Duration written as "90m" in JSON (numbers are
// seconds).
type Duration time.Duration

func (d Duration) MarshalJSON() ([]byte, error) {
	if d == 0 {
		return []byte(`""`), nil
	}
	return json.Marshal(time.Duration(d).String())
}

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		var n float64
		if err := json.Unmarshal(b, &n); err != nil {
			return fmt.Errorf("duration: %s", b)
		}
		*d = Duration(time.Duration(n * float64(time.Second)))
		return nil
	}
	if s == "" {
		*d = 0
		return nil
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// D is the time.Duration.
func (d Duration) D() time.Duration { return time.Duration(d) }

// Limits cap a run. Zero means no limit (loops and review loops get
// default caps, see defaults). Hitting a limit pauses the run and asks.
type Limits struct {
	MaxIterations int      `json:"max_iterations,omitempty"` // loop iterations, review rounds, watch events, pipeline stages run
	MaxDuration   Duration `json:"max_duration,omitempty"`   // wall time while running (pauses do not count)
	MaxCost       float64  `json:"max_cost,omitempty"`       // USD, from the sessions' usage
}

// Stop condition kinds of a loop.
const (
	StopCommand = "command" // a shell command exits 0
	StopTests   = "tests"   // the project's tests pass (command, or detected)
	StopJudge   = "judge"   // a judge model through the gateway says the goal is met
	StopReport  = "report"  // the agent reports done with the paddock report tool
)

// StopCondition ends a loop.
type StopCondition struct {
	Kind    string   `json:"kind"`
	Command string   `json:"command,omitempty"` // command / tests (tests: detected when empty)
	Timeout Duration `json:"timeout,omitempty"` // command / tests, default 10m
	// Judge: the model (default PADDOCK_JUDGE_MODEL, else one picked from
	// the gateway's list) and extra instructions.
	Model    string `json:"model,omitempty"`
	Criteria string `json:"criteria,omitempty"`
}

// Loop configures loop-until-done.
type Loop struct {
	Stop StopCondition `json:"stop"`
	// Prompt is each iteration's instruction (template, see Expand);
	// default a standard one around the goal.
	Prompt string `json:"prompt,omitempty"`
}

// Review configures implement + review.
type Review struct {
	Author   Member `json:"author"`
	Reviewer Member `json:"reviewer"`
	// MaxRounds caps the rounds (default 5; Limits.MaxIterations wins
	// when set).
	MaxRounds int `json:"max_rounds,omitempty"`
	// Prompt templates; defaults ask the reviewer for a final line
	// "VERDICT: APPROVE" or "VERDICT: CHANGES".
	AuthorPrompt   string `json:"author_prompt,omitempty"`
	ReviewerPrompt string `json:"reviewer_prompt,omitempty"`
	// SameVendor allows the reviewer to be the same agent program.
	SameVendor bool `json:"same_vendor,omitempty"`
}

// Stage is one stage of a pipeline.
type Stage struct {
	Name   string `json:"name"`
	Member        // agent, model, mode for the stage
	// Prompt is the stage's instruction (template; {{previous}} is the
	// previous stage's result).
	Prompt string `json:"prompt"`
}

// Pipeline configures ordered stages with handoffs.
type Pipeline struct {
	Stages []Stage `json:"stages"`
}

// Watch sources.
const (
	WatchPR     = "pr"     // a GitHub pull request: until merged or closed
	WatchCI     = "ci"     // GitHub checks of a ref: until success
	WatchDeploy = "deploy" // a command: until it exits 0 (or its output matches Until)
)

// Watch configures a watch workflow.
type Watch struct {
	Source  string `json:"source"`
	Repo    string `json:"repo,omitempty"` // owner/name (default: from the project's origin)
	PR      int    `json:"pr,omitempty"`
	Ref     string `json:"ref,omitempty"`     // ci: branch or sha
	Command string `json:"command,omitempty"` // deploy
	Until   string `json:"until,omitempty"`   // deploy: regexp on the output that means done (default: exit 0)
	// Interval between checks (default 60s, at least 30s; GitHub's
	// X-Poll-Interval is honoured). Requests are conditional (ETag), so
	// unchanged state costs no rate limit.
	Interval Duration `json:"interval,omitempty"`
	// Helper is the agent spawned for each event; its task is HelperPrompt
	// (template; {{event}} describes the event).
	Helper       Member `json:"helper"`
	HelperPrompt string `json:"helper_prompt,omitempty"`
}

// Definition is a workflow: a built-in or a saved custom template.
type Definition struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Kind        string `json:"kind"`
	Builtin     bool   `json:"builtin,omitempty"`

	// Defaults for a start: where and what.
	Project string `json:"project,omitempty"`
	Dir     string `json:"dir,omitempty"`
	Goal    string `json:"goal,omitempty"`
	Title   string `json:"title,omitempty"`

	// Team kinds (single, lead_workers, versions); Lead is also the agent
	// of a loop and the watcher of a watch.
	Lead    Member   `json:"lead,omitempty"`
	Workers []Member `json:"workers,omitempty"`

	Loop     *Loop     `json:"loop,omitempty"`
	Review   *Review   `json:"review,omitempty"`
	Pipeline *Pipeline `json:"pipeline,omitempty"`
	Watch    *Watch    `json:"watch,omitempty"`

	Limits Limits `json:"limits,omitempty"`
	// Mode is the permission mode every agent of a run works in, unless
	// its member sets its own: ask (the default: edits and commands wait
	// for a person), edit (edits inside the workspace go ahead, commands
	// ask), plan or bypass. While an agent of a run waits for an answer
	// the run says so (Run.Asking).
	Mode        string `json:"mode,omitempty"`
	AutoApprove bool   `json:"auto_approve,omitempty"`
	Direct      bool   `json:"direct,omitempty"`
	Worktree    *bool  `json:"worktree,omitempty"`

	Created time.Time `json:"created,omitempty"`
	Updated time.Time `json:"updated,omitempty"`
}

// Badge is the kind's own board badge key ("" for none).
func (d *Definition) Badge() string {
	switch d.Kind {
	case KindLoop, KindReview:
		return BadgeLoop
	case KindWatch:
		return BadgeWatch
	}
	return ""
}

// Builtins are the workflows every install has; start them with a goal
// (and the kind's settings) or save a customised copy.
func Builtins() []Definition {
	return []Definition{
		{ID: KindSingle, Kind: KindSingle, Builtin: true, Name: "Single agent", Description: "One agent; its own sub-agents hang below it."},
		{ID: KindLead, Kind: KindLead, Builtin: true, Name: "Lead + workers", Description: "A lead that delegates parts to agents of any vendor."},
		{ID: KindVersions, Kind: KindVersions, Builtin: true, Name: "Versions", Description: "N agents each do a version; the lead compares and picks or merges."},
		{ID: KindLoop, Kind: KindLoop, Builtin: true, Name: "Loop until done", Description: "The same goal, one node per iteration, until the stop condition holds.",
			Loop: &Loop{Stop: StopCondition{Kind: StopTests}}},
		{ID: KindReview, Kind: KindReview, Builtin: true, Name: "Implement + review", Description: "An author and a reviewer of another vendor alternate until the reviewer approves.",
			Review: &Review{Author: Member{Agent: "claude"}, Reviewer: Member{Agent: "codex"}}},
		{ID: KindPipeline, Kind: KindPipeline, Builtin: true, Name: "Pipeline", Description: "Plan → implement → test → review, each stage its own agent, handed off automatically.",
			Pipeline: &Pipeline{Stages: []Stage{
				{Name: "plan", Member: Member{Agent: "claude"}, Prompt: "Write a short implementation plan for the goal in PLAN.md. Do not implement yet.\n\nGoal: {{goal}}"},
				{Name: "implement", Member: Member{Agent: "codex"}, Prompt: "Implement the plan in PLAN.md.\n\nGoal: {{goal}}\n\nPrevious stage: {{previous}}"},
				{Name: "test", Member: Member{Agent: "codex"}, Prompt: "Add or fix tests for the change and make them pass.\n\nGoal: {{goal}}\n\nPrevious stage: {{previous}}"},
				{Name: "review", Member: Member{Agent: "claude"}, Prompt: "Review the change against the goal and the plan; fix small problems, list the rest.\n\nGoal: {{goal}}\n\nPrevious stage: {{previous}}"},
			}}},
		{ID: KindWatch, Kind: KindWatch, Builtin: true, Name: "Watch", Description: "A long-lived node watches a PR / CI / deploy and spawns helpers on events until it ends.",
			Watch: &Watch{Source: WatchPR}},
	}
}

// Validate checks a definition and fills defaults.
func (d *Definition) Validate() error {
	d.Kind = strings.TrimSpace(d.Kind)
	if d.Kind == "" {
		d.Kind = KindSingle
	}
	if d.Lead.Agent == "" {
		d.Lead.Agent = "claude"
	}
	if d.Mode != "" {
		pm := agentd.NormalizeMode(d.Mode)
		if pm == "" {
			return fmt.Errorf("unknown permission mode %q (%s)", d.Mode, strings.Join(agentd.Modes, ", "))
		}
		d.Mode = pm
	}
	switch d.Kind {
	case KindSingle, KindLead:
	case KindVersions:
		if len(d.Workers) < 2 {
			return fmt.Errorf("versions needs at least two workers")
		}
	case KindLoop:
		if d.Loop == nil {
			d.Loop = &Loop{Stop: StopCondition{Kind: StopTests}}
		}
		switch d.Loop.Stop.Kind {
		case StopCommand:
			if strings.TrimSpace(d.Loop.Stop.Command) == "" {
				return fmt.Errorf("loop: the command stop condition needs a command")
			}
		case StopTests, StopJudge, StopReport:
		case "":
			d.Loop.Stop.Kind = StopTests
		default:
			return fmt.Errorf("loop: unknown stop condition %q (command, tests, judge, report)", d.Loop.Stop.Kind)
		}
		if d.Limits.MaxIterations == 0 {
			d.Limits.MaxIterations = 10
		}
	case KindReview:
		if d.Review == nil {
			return fmt.Errorf("review: give author and reviewer")
		}
		if d.Review.Author.Agent == "" {
			d.Review.Author.Agent = d.Lead.Agent
		}
		if d.Review.Reviewer.Agent == "" {
			return fmt.Errorf("review: give the reviewer's agent")
		}
		if d.Review.Reviewer.Agent == d.Review.Author.Agent && !d.Review.SameVendor {
			return fmt.Errorf("review: the reviewer should be another vendor's agent than the author (%s); set same_vendor to allow it", d.Review.Author.Agent)
		}
		if d.Limits.MaxIterations == 0 {
			d.Limits.MaxIterations = d.Review.MaxRounds
		}
		if d.Limits.MaxIterations == 0 {
			d.Limits.MaxIterations = 5
		}
	case KindPipeline:
		if d.Pipeline == nil || len(d.Pipeline.Stages) == 0 {
			return fmt.Errorf("pipeline: give at least one stage")
		}
		for i := range d.Pipeline.Stages {
			s := &d.Pipeline.Stages[i]
			if s.Name == "" {
				s.Name = fmt.Sprintf("stage-%d", i+1)
			}
			if s.Agent == "" {
				s.Agent = d.Lead.Agent
			}
			if strings.TrimSpace(s.Prompt) == "" {
				s.Prompt = "{{goal}}\n\nPrevious stage: {{previous}}"
			}
		}
	case KindWatch:
		if d.Watch == nil {
			return fmt.Errorf("watch: give what to watch")
		}
		w := d.Watch
		switch w.Source {
		case WatchPR:
			if w.PR <= 0 {
				return fmt.Errorf("watch: give the pull request number")
			}
		case WatchCI:
			if w.Ref == "" {
				return fmt.Errorf("watch: give the ref (branch or sha) whose checks to watch")
			}
		case WatchDeploy:
			if strings.TrimSpace(w.Command) == "" {
				return fmt.Errorf("watch: give the command that checks the deploy")
			}
		default:
			return fmt.Errorf("watch: unknown source %q (pr, ci, deploy)", w.Source)
		}
		if w.Helper.Agent == "" {
			w.Helper.Agent = d.Lead.Agent
		}
		if w.Interval.D() == 0 {
			w.Interval = Duration(time.Minute)
		}
		if w.Interval.D() < 30*time.Second {
			w.Interval = Duration(30 * time.Second)
		}
		if d.Limits.MaxIterations == 0 {
			d.Limits.MaxIterations = 20
		}
	default:
		return fmt.Errorf("unknown workflow kind %q (%s)", d.Kind, strings.Join(Kinds, ", "))
	}
	return nil
}

// member is m in the run's mode when it sets none of its own.
func (d *Definition) member(m Member) Member {
	if m.Mode == "" {
		m.Mode = d.Mode
	}
	return m
}

// Expand fills a prompt template: {{goal}}, {{iteration}}, {{round}},
// {{previous}}, {{feedback}}, {{event}}, {{stage}} and any start
// variable {{name}}.
func Expand(tpl string, vars map[string]string) string {
	if !strings.Contains(tpl, "{{") {
		return tpl
	}
	var b strings.Builder
	for {
		i := strings.Index(tpl, "{{")
		if i < 0 {
			b.WriteString(tpl)
			break
		}
		j := strings.Index(tpl[i:], "}}")
		if j < 0 {
			b.WriteString(tpl)
			break
		}
		b.WriteString(tpl[:i])
		key := strings.TrimSpace(tpl[i+2 : i+j])
		if v, ok := vars[key]; ok {
			b.WriteString(v)
		} else {
			b.WriteString(tpl[i : i+j+2])
		}
		tpl = tpl[i+j+2:]
	}
	return b.String()
}
