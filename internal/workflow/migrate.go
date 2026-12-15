package workflow

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// Before rules there were three things that started work by themselves:
// schedules and triggers (their own tables) and watch runs (a long-lived
// run). migrate makes each a rule, keeping a schedule's or trigger's id
// (so its runs, its webhook URL and its watcher state carry on), and ends
// the runs of the kinds that are gone: a watch's (its rule goes on from
// what it had seen) and a loop's (the session goal replaced it). It runs
// once: at the first Open of a workflows.db that still has the old tables
// (made by any Paddock before 0.0.22: 0.0.7 to 0.0.21 moved the rows at
// every start but kept the tables), and drops them, so a Paddock from
// 0.0.1 on still comes up with its schedules and triggers as rules.

// oldSchedule is a schedule as saved before rules.
type oldSchedule struct {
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
	TZ         string            `json:"tz,omitempty"`
	Missed     string            `json:"missed,omitempty"`
	Overlap    string            `json:"overlap,omitempty"`
	Paused     bool              `json:"paused,omitempty"`
	NextRun    *time.Time        `json:"next_run,omitempty"`
	LastRun    *time.Time        `json:"last_run,omitempty"`
	LastRunID  string            `json:"last_run_id,omitempty"`
	LastError  string            `json:"last_error,omitempty"`
	Runs       int               `json:"runs"`
	Skipped    int               `json:"skipped,omitempty"`
	Created    time.Time         `json:"created"`
}

// oldTrigger is a trigger as saved before rules.
type oldTrigger struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Kind       string            `json:"kind"`
	Workflow   string            `json:"workflow,omitempty"`
	Definition *Definition       `json:"definition,omitempty"`
	Project    string            `json:"project,omitempty"`
	Dir        string            `json:"dir,omitempty"`
	Goal       string            `json:"goal,omitempty"`
	Vars       map[string]string `json:"vars,omitempty"`
	Limits     *Limits           `json:"limits,omitempty"`
	Branch     string            `json:"branch,omitempty"`
	Repo       string            `json:"repo,omitempty"`
	Events     []string          `json:"events,omitempty"`
	Interval   Duration          `json:"interval,omitempty"`
	Watch      []string          `json:"watch,omitempty"`
	Patterns   []string          `json:"patterns,omitempty"`
	Debounce   Duration          `json:"debounce,omitempty"`
	Token      string            `json:"token,omitempty"`
	Overlap    string            `json:"overlap,omitempty"`
	Cooldown   Duration          `json:"cooldown,omitempty"`
	Paused     bool              `json:"paused,omitempty"`
	LastFired  *time.Time        `json:"last_fired,omitempty"`
	LastRunID  string            `json:"last_run_id,omitempty"`
	LastError  string            `json:"last_error,omitempty"`
	Fired      int               `json:"fired"`
	State      json.RawMessage   `json:"state,omitempty"`
	Created    time.Time         `json:"created"`
}

// startsOf is the WHERE and WHAT of what an old schedule or trigger
// started: a team of a shape with the goal as its task; a loop sets the
// goal instead. A watch cannot be started by a rule (a watch is a rule's
// WHEN now): ok is false.
func startsOf(workflow string, def *Definition, project, dir, goal string, vars map[string]string, lim *Limits) (Where, What, bool) {
	where := Where{Workflow: workflow, Definition: def, Project: project, Dir: dir}
	what := What{Do: DoTask, Text: goal, Vars: vars, Limits: lim}
	kind := workflow
	if def != nil && def.Kind != "" {
		kind = def.Kind
	}
	switch kind {
	case KindLoop:
		what.Do = DoGoal
		if def != nil {
			d := *def
			d.Kind, d.Loop = KindSingle, nil
			where.Definition = &d
		}
		where.Workflow = KindSingle
	case KindWatch:
		return where, what, false
	}
	return where, what, true
}

const cannotStartWatch = "it started a watch, which a rule cannot start: make it a rule whose WHEN watches the PR, CI or deploy"

// oldTables: the workflows.db still has the tables of before rules.
func (d *db) oldTables() bool {
	var n int
	_ = d.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('schedules', 'triggers')`).Scan(&n)
	return n > 0
}

func (e *Engine) migrate() error {
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	put := func(r AutoRule) error {
		disabled, lastErr := r.Disabled, r.LastError
		_ = r.validate() // its defaults (a watch's interval…)
		r.Disabled, r.LastError = disabled, lastErr
		b, _ := json.Marshal(r)
		_, err := tx.Exec(`INSERT INTO rules(id, data, created, updated) VALUES(?,?,?,?) ON CONFLICT(id) DO NOTHING`,
			r.ID, string(b), ts(r.Created), ts(time.Now()))
		return err
	}
	rows := func(table string) ([]string, error) {
		q, err := tx.Query(`SELECT data FROM ` + table)
		if err != nil {
			return nil, err
		}
		defer q.Close()
		var out []string
		for q.Next() {
			var s string
			if err := q.Scan(&s); err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, q.Err()
	}

	// Schedules.
	list, err := rows("schedules")
	if err != nil {
		return err
	}
	for _, s := range list {
		var o oldSchedule
		if json.Unmarshal([]byte(s), &o) != nil || o.ID == "" {
			continue
		}
		where, what, ok := startsOf(o.Workflow, o.Definition, o.Project, o.Dir, o.Goal, o.Vars, o.Limits)
		r := AutoRule{ID: o.ID, Name: o.Name, When: When{Kind: WhenSchedule, Cron: o.Cron, TZ: o.TZ, Missed: o.Missed, Overlap: o.Overlap},
			Where: where, What: what, Disabled: o.Paused, NextRun: o.NextRun, LastRun: o.LastRun, LastRunID: o.LastRunID,
			LastError: o.LastError, Runs: o.Runs, Skipped: o.Skipped, Created: o.Created, Updated: time.Now().UTC()}
		if !ok {
			r.Disabled, r.LastError = true, cannotStartWatch
		}
		if err := put(r); err != nil {
			return err
		}
	}

	// Triggers.
	if list, err = rows("triggers"); err != nil {
		return err
	}
	for _, s := range list {
		var o oldTrigger
		if json.Unmarshal([]byte(s), &o) != nil || o.ID == "" {
			continue
		}
		where, what, ok := startsOf(o.Workflow, o.Definition, o.Project, o.Dir, o.Goal, o.Vars, o.Limits)
		r := AutoRule{ID: o.ID, Name: o.Name, When: When{Kind: o.Kind, Branch: o.Branch, Repo: o.Repo, Events: o.Events, Interval: o.Interval,
			Dirs: o.Watch, Patterns: o.Patterns, Debounce: o.Debounce, Token: o.Token, Overlap: o.Overlap, Cooldown: o.Cooldown},
			Where: where, What: what, Disabled: o.Paused, LastRun: o.LastFired, LastRunID: o.LastRunID, LastError: o.LastError,
			Runs: o.Fired, State: o.State, Created: o.Created, Updated: time.Now().UTC()}
		if !ok {
			r.Disabled, r.LastError = true, cannotStartWatch
		}
		if err := put(r); err != nil {
			return err
		}
	}
	// The old tables go: nothing reads them, and this runs no more.
	if _, err := tx.Exec(`DROP TABLE schedules; DROP TABLE triggers`); err != nil {
		return err
	}

	// Watch, loop and implement + review runs that are not over.
	var ended []*Run
	q, err := tx.Query(`SELECT data FROM runs WHERE kind IN (?, ?, ?) AND status NOT IN (?, ?, ?)`, KindWatch, KindLoop, KindReview, RunDone, RunFailed, RunStopped)
	if err != nil {
		return err
	}
	var runs []*Run
	for q.Next() {
		var s string
		if err := q.Scan(&s); err != nil {
			q.Close()
			return err
		}
		var run Run
		if json.Unmarshal([]byte(s), &run) == nil {
			runs = append(runs, &run)
		}
	}
	q.Close()
	now := time.Now().UTC()
	for _, run := range runs {
		reason := "the loop kind is gone: set a goal on the conversation instead"
		if run.Kind == KindReview {
			reason = "implement + review is gone: put a review rule on the agent instead"
		}
		if run.Kind == KindWatch && run.Def.Watch != nil {
			r := watchRule(run)
			if err := put(r); err != nil {
				return err
			}
			reason = "it is the rule " + r.ID + " now"
		}
		run.Status, run.Reason, run.Updated, run.Ended, run.Approval = RunStopped, reason, now, &now, ""
		for i := range run.Steps {
			if run.Steps[i].Status == StepRunning {
				run.Steps[i].Status, run.Steps[i].Ended = StepStopped, &now
			}
		}
		b, _ := json.Marshal(run)
		if _, err := tx.Exec(`UPDATE runs SET status=?, data=?, updated=? WHERE id=?`, run.Status, string(b), ts(now), run.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM approvals WHERE run=?`, run.ID); err != nil {
			return err
		}
		ended = append(ended, run)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// Their agents stop (a watch's watcher and helpers, a loop's last
	// iteration's).
	if e.rt != nil {
		for _, run := range ended {
			for _, s := range run.sessions() {
				e.rt.Stop(context.Background(), s)
			}
			e.rt.Tag(run.Team, e.tag(run), "")
		}
	}
	return nil
}

// watchRule is the rule a watch run becomes: WHEN its PR / CI / deploy
// changes, a new agent (the helper) in its folder handles the event. It
// starts from what the watch had seen.
func watchRule(run *Run) AutoRule {
	w := run.Def.Watch
	var st watchState
	_ = json.Unmarshal(run.State, &st)
	when := When{Kind: WhenWatch, Source: w.Source, Repo: firstNonEmpty(w.Repo, st.Repo), PR: w.PR, Ref: w.Ref, Command: w.Command, Until: w.Until, Interval: w.Interval}
	helper := w.Helper
	if helper.Agent == "" {
		helper = run.Def.Lead
	}
	text := "Handle it: investigate, fix what is needed in your working directory, commit and push when it is fixed (if you have push access), then report with the paddock report tool."
	if p := strings.TrimSpace(w.HelperPrompt); p != "" {
		// The old template's variables have the event's names now.
		text = strings.NewReplacer("{{event_summary}}", "{{event.summary}}", "{{event_json}}", "{{event}}", "{{watching}}", "{{event.watching}}", "{{marker}}", "").Replace(p)
	}
	if g := strings.TrimSpace(run.Goal); g != "" && !strings.HasPrefix(g, "Watch ") {
		text += "\n\nOverall goal: " + g
	}
	return AutoRule{ID: "rul_" + strings.TrimPrefix(run.ID, "run_"), Name: run.Name, When: when,
		Where: Where{Workflow: KindSingle, Definition: &Definition{Kind: KindSingle, Lead: helper, Mode: run.Def.Mode, AutoApprove: run.Def.AutoApprove, Direct: run.Def.Direct},
			Project: run.Project, Dir: run.Dir},
		What: What{Do: DoTask, Text: text}, State: run.State, Created: run.Started, Updated: time.Now().UTC()}
}
