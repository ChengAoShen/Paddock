package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// job is a runner's handle on its run.
type job struct {
	e      *Engine
	c      *runCtl
	reason string // why it finished (done)
}

type runnerFunc func(ctx context.Context, x *job) error

func (x *job) runner() runnerFunc {
	switch x.c.run.Kind {
	case KindGoal:
		return runGoal
	case KindPlace:
		return runPlace
	case KindReview:
		return runReview
	case KindPipeline:
		return runPipeline
	case KindLoop, KindWatch:
		return runGone
	}
	return runTeam
}

// runGone ends a run of a kind that is gone (a loop, a watch) that was
// still going when this Paddock started; Open ends them first, so this
// is for a resume by hand.
func runGone(ctx context.Context, x *job) error {
	return fmt.Errorf("%s runs are gone: a loop is a goal now, a watch a rule", x.c.run.Kind)
}

// run is a snapshot of the run.
func (x *job) run() *Run {
	x.e.mu.Lock()
	defer x.e.mu.Unlock()
	return x.c.run.clone()
}

func (x *job) def() Definition { return x.run().Def }

// vars are the template variables of the run.
func (x *job) vars(extra map[string]string) map[string]string {
	r := x.run()
	v := map[string]string{"goal": r.Goal, "title": r.Name, "dir": r.Dir, "project": r.Project}
	if len(r.Event) > 0 {
		v["event"] = string(r.Event)
	}
	for k, s := range r.Vars {
		v[k] = s
	}
	for k, s := range extra {
		v[k] = s
	}
	// The goal may use the variables too ({{iteration}}, {{event}}, …).
	v["goal"] = Expand(v["goal"], v)
	return v
}

// gate is checked before each new step: a requested pause, then the
// iteration, cost and duration limits.
func (x *job) gate(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r := x.run()
	cost := x.e.rt.Cost(r.sessions())
	if cost != r.Cost {
		x.e.update(x.c, func(r *Run) { r.Cost = cost })
	}
	x.e.mu.Lock()
	pause := x.c.pause
	x.e.mu.Unlock()
	if pause {
		return errPaused
	}
	l := r.Limits
	if l.MaxIterations > 0 && r.Iteration >= l.MaxIterations {
		return &LimitError{Limit: "iterations", Used: float64(r.Iteration), Max: float64(l.MaxIterations)}
	}
	if l.MaxCost > 0 && cost >= l.MaxCost {
		return &LimitError{Limit: "cost", Used: cost, Max: l.MaxCost}
	}
	if l.MaxDuration > 0 && r.Elapsed.D() >= l.MaxDuration.D() {
		return &LimitError{Limit: "duration", Used: r.Elapsed.D().Seconds(), Max: l.MaxDuration.D().Seconds()}
	}
	return nil
}

// briefMark starts what a run tells its agents (one of Paddock's five
// note marks).
const briefMark = "[Paddock brief]"

func (x *job) marker(n int, kind string) string {
	return fmt.Sprintf("[Paddock workflow %s · %s %d]", x.c.run.ID, kind, n)
}

// addStep records a started step and returns its index.
func (x *job) addStep(s Step) int {
	s.Started = x.e.clock.Now().UTC()
	if s.Status == "" {
		s.Status = StepRunning
	}
	var i int
	x.e.update(x.c, func(r *Run) {
		r.Steps = append(r.Steps, s)
		i = len(r.Steps) - 1
	})
	x.e.ev.publish(EvStep, map[string]any{"run": x.c.run.ID, "step": s})
	return i
}

// finishStep closes step i.
func (x *job) finishStep(i int, status, verdict, summary string) {
	var s Step
	cost := 0.0
	if sess := x.step(i).Session; sess != "" {
		cost = x.e.rt.Cost([]string{sess})
	}
	x.e.update(x.c, func(r *Run) {
		now := x.e.clock.Now().UTC()
		st := &r.Steps[i]
		st.Status, st.Verdict, st.Summary, st.Ended, st.Cost = status, verdict, truncate(summary, 4000), &now, cost
		s = *st
		r.Cost = x.e.rt.Cost(r.sessions())
	})
	x.e.ev.publish(EvStep, map[string]any{"run": x.c.run.ID, "step": s})
}

func (x *job) step(i int) Step {
	x.e.mu.Lock()
	defer x.e.mu.Unlock()
	return x.c.run.Steps[i]
}

// last finds the last step of a kind (-1 when none).
func (x *job) last(kinds ...string) (int, Step) {
	x.e.mu.Lock()
	defer x.e.mu.Unlock()
	st := x.c.run.Steps
	for i := len(st) - 1; i >= 0; i-- {
		for _, k := range kinds {
			if st[i].Kind == k {
				return i, st[i]
			}
		}
	}
	return -1, Step{}
}

// tree records the tree's team and root and tags the team.
func (x *job) tree(n Node, lead string) {
	x.e.update(x.c, func(r *Run) {
		if r.Team == "" {
			r.Team = n.Team
		}
		if r.Root == "" {
			r.Root = n.Session
		}
	})
	r := x.run()
	x.e.rt.Tag(r.Team, x.e.tag(r), lead)
}

func (x *job) bump() {
	x.e.update(x.c, func(r *Run) { r.Iteration++ })
	r := x.run()
	x.e.rt.Tag(r.Team, x.e.tag(r), "")
}

// await waits for step i's turn. A session that ended before the turn
// finished (agentd restarted mid-turn) is prompted again to continue.
func (x *job) await(ctx context.Context, i int) (Turn, error) {
	s := x.step(i)
	t, err := x.e.rt.WaitTurn(ctx, s.Session, s.Marker)
	if !errors.Is(err, ErrSessionEnded) {
		return t, err
	}
	m := s.Marker + " (continued)"
	x.e.update(x.c, func(r *Run) { r.Steps[i].Marker = m })
	if err := x.e.rt.Prompt(ctx, s.Session, m+"\nYour previous turn was interrupted. Continue the work.\n\n"+s.Prompt); err != nil {
		return Turn{}, err
	}
	return x.e.rt.WaitTurn(ctx, s.Session, m)
}

func (x *job) node(m Member, name, role, prompt, title string) NodeSpec {
	d := x.def()
	m = d.member(m)
	m.Name, m.Role = firstNonEmpty(name, m.Name), firstNonEmpty(role, m.Role)
	return NodeSpec{Member: m, Prompt: prompt, Title: title, Direct: d.Direct, AutoApprove: d.AutoApprove}
}

func (x *job) treeSpec(template string, lead Member, workers []Member, goal string) TreeSpec {
	d := x.def()
	ws := make([]Member, len(workers))
	for i, w := range workers {
		ws[i] = d.member(w)
	}
	return TreeSpec{Template: template, Title: x.run().Name, Goal: goal, Dir: d.Dir, Lead: d.member(lead), Workers: ws,
		Worktree: d.Worktree, Direct: d.Direct, AutoApprove: d.AutoApprove}
}

// ---- team templates: single, lead_workers, versions ----

func runTeam(ctx context.Context, x *job) error {
	r := x.run()
	if r.Team == "" {
		if err := x.gate(ctx); err != nil {
			return err
		}
		m := x.marker(1, "task")
		goal := x.vars(nil)["goal"] + "\n\n" + m
		n, err := x.e.rt.NewTree(ctx, x.treeSpec(r.Kind, r.Def.Lead, r.Def.Workers, goal))
		if err != nil {
			return err
		}
		x.tree(n, "")
		x.addStep(Step{N: 1, Kind: "lead", Name: "lead", Session: n.Session, Agent: r.Def.Lead.Agent, Model: r.Def.Lead.Model, Marker: m, Prompt: goal})
		x.bump()
	} else if i, s := x.last("lead"); i >= 0 && r.Interrupted {
		// Its turn was cancelled (a limit, paused now, Paddock stopped):
		// tell the lead to carry on.
		if s.Status == StepRunning {
			x.finishStep(i, StepDone, "interrupted", "")
		}
		x.e.update(x.c, func(r *Run) { r.Interrupted = false })
		m := x.marker(r.Iteration+1, "continue")
		p := m + "\nYour work was interrupted (" + firstNonEmpty(r.Reason, "a pause, a limit or a restart of Paddock") + ") and may continue now. Carry on with the task and report when done."
		if err := x.e.rt.Prompt(ctx, s.Session, p); err != nil {
			return err
		}
		x.addStep(Step{N: r.Iteration + 1, Kind: "lead", Name: "lead", Session: s.Session, Agent: s.Agent, Model: s.Model, Marker: m, Prompt: p})
		x.bump()
	}
	i, _ := x.last("lead")
	if r.Kind == KindSingle {
		// A single agent gets the goal as it is, with no brief asking it
		// to report: its turn ending is the end of the work (as a loop
		// iteration's or a pipeline stage's), its report, if it made one,
		// what it says.
		t, err := x.await(ctx, i)
		if err != nil {
			return err
		}
		status, sum := x.e.rt.Report(x.step(i).Session)
		sum = firstNonEmpty(sum, t.Text)
		if status == "failed" || t.Error != "" || t.StopReason == "refusal" {
			x.finishStep(i, StepFailed, "failed", sum)
			return fmt.Errorf("the agent did not finish: %s", truncate(firstNonEmpty(sum, t.Error, t.StopReason), 300))
		}
		x.finishStep(i, StepDone, firstNonEmpty(status, "done"), sum)
		return nil
	}
	status, err := x.e.rt.WaitTeam(ctx, x.run().Team)
	if err != nil {
		return err
	}
	_, sum := x.e.rt.Report(x.step(i).Session)
	if status == "failed" {
		x.finishStep(i, StepFailed, "failed", sum)
		return fmt.Errorf("the lead reported failure: %s", firstNonEmpty(sum, "no summary"))
	}
	x.finishStep(i, StepDone, "done", sum)
	return nil
}

// ---- a task for a place ----

// runPlace gives an existing place (whoever has it now) the task and
// waits for its turn: a rule's task or hand-off for a place.
func runPlace(ctx context.Context, x *job) error {
	i, s := x.last("task")
	if i < 0 {
		if err := x.gate(ctx); err != nil {
			return err
		}
		r := x.run()
		session, team := x.e.rt.Place(r.Def.Place)
		if session == "" {
			return fmt.Errorf("the place %s is gone", r.Def.Place)
		}
		m := x.marker(1, "task")
		prompt := x.vars(nil)["goal"] + "\n\n" + m
		if err := x.e.rt.Prompt(ctx, session, prompt); err != nil {
			return err
		}
		x.e.update(x.c, func(r *Run) { r.Team, r.Root = team, session })
		i = x.addStep(Step{N: 1, Kind: "task", Name: "task", Session: session, Marker: m, Prompt: prompt})
		x.bump()
		s = x.step(i)
	}
	if s.Status != StepRunning {
		return nil
	}
	t, err := x.await(ctx, i)
	if err != nil {
		return err
	}
	status, sum := x.e.rt.Report(s.Session)
	sum = firstNonEmpty(sum, t.Text)
	if status == "failed" || t.Error != "" || t.StopReason == "refusal" {
		x.finishStep(i, StepFailed, "failed", sum)
		return fmt.Errorf("the place did not finish: %s", truncate(firstNonEmpty(sum, t.Error, t.StopReason), 300))
	}
	x.finishStep(i, StepDone, firstNonEmpty(status, "done"), sum)
	return nil
}

// ---- a goal ----

// runGoal sets the goal on a new agent (or on Def.Place) and waits for
// the goal to end: agentd runs it (the program's own /goal where it has
// one, else Paddock's rounds; the agent says when it is met).
func runGoal(ctx context.Context, x *job) error {
	i, s := x.last("goal")
	if i < 0 {
		if err := x.gate(ctx); err != nil {
			return err
		}
		r := x.run()
		d := r.Def
		var session string
		if d.Place != "" {
			var team string
			if session, team = x.e.rt.Place(d.Place); session == "" {
				return fmt.Errorf("the place %s is gone", d.Place)
			}
			x.e.update(x.c, func(r *Run) { r.Team, r.Root = team, session })
		} else {
			// A single agent with no first prompt: its first turn is the
			// goal's.
			node, err := x.e.rt.NewTree(ctx, x.treeSpec(KindSingle, d.Lead, nil, ""))
			if err != nil {
				return err
			}
			x.tree(node, "")
			session = node.Session
		}
		goal := x.vars(nil)["goal"]
		if err := x.e.rt.SetGoal(ctx, session, goal); err != nil {
			return err
		}
		i = x.addStep(Step{N: 1, Kind: "goal", Name: "goal", Session: session, Agent: d.Lead.Agent, Model: d.Lead.Model, Prompt: goal})
		x.bump()
		s = x.step(i)
	}
	if s.Status != StepRunning {
		return nil
	}
	state, note, err := x.e.rt.WaitGoal(ctx, s.Session)
	if err != nil {
		return err
	}
	switch state {
	case "done":
		x.finishStep(i, StepDone, state, note)
		x.reason = "goal met"
		return nil
	case "failed":
		x.finishStep(i, StepFailed, state, note)
		return fmt.Errorf("the goal failed: %s", firstNonEmpty(note, "no reason given"))
	}
	// Paused (its rounds ran out, its program's limit) or stopped: the
	// run is over, the goal stays with the agent for a person to go on.
	x.finishStep(i, StepDone, state, note)
	x.reason = "goal " + state
	return nil
}

// ---- implement + review ----

const defaultAuthorPrompt = `{{marker}}
You are the author in an implement + review loop (round {{round}}). A reviewer from another vendor reviews your work after each round.

{{feedback}}Goal:
{{goal}}`

const defaultReviewerPrompt = `{{marker}}
You are the reviewer in an implement + review loop (round {{round}}). The author's work is in your working directory (the same files). Review it against the goal: correctness, tests, edge cases, clarity. Do not change files.
End your reply with exactly one line:
VERDICT: APPROVE    (when it is good to merge)
VERDICT: CHANGES    (otherwise; list the changes needed above it)

Goal:
{{goal}}`

var verdictRe = regexp.MustCompile(`(?im)^\W*VERDICT:\s*(APPROVE[DS]?|CHANGES|REQUEST[_ ]CHANGES|REJECT(?:ED)?)\b`)

// Verdict reads a reviewer's verdict: its last VERDICT line, else its
// report (done = approve). ok is false when it gave none.
func Verdict(text, reportStatus string) (approve, ok bool) {
	if m := verdictRe.FindAllStringSubmatch(text, -1); len(m) > 0 {
		v := strings.ToUpper(m[len(m)-1][1])
		return strings.HasPrefix(v, "APPROVE"), true
	}
	switch reportStatus {
	case "done":
		return true, true
	case "blocked", "failed":
		return false, true
	}
	return false, false
}

type reviewState struct {
	Reviewer string `json:"reviewer,omitempty"`
}

func runReview(ctx context.Context, x *job) error {
	d := x.def()
	rv := d.Review
	var st reviewState
	_ = json.Unmarshal(x.run().State, &st)
	for {
		i, last := x.last("author", "review")
		if i >= 0 && last.Status == StepRunning {
			t, err := x.await(ctx, i)
			if err != nil {
				return err
			}
			if last.Kind == "author" {
				x.finishStep(i, StepDone, "", t.Text)
			} else {
				status, _ := x.e.rt.Report(last.Session)
				approve, ok := Verdict(t.Text, status)
				v := "changes"
				if approve {
					v = "approve"
				} else if !ok {
					v = "changes"
					t.Text += "\n\n(No VERDICT line: treated as changes requested.)"
				}
				x.finishStep(i, StepDone, v, t.Text)
				if approve {
					x.reason = "approved"
					return nil
				}
			}
			continue
		}
		r := x.run()
		if i >= 0 && last.Kind == "author" {
			// The reviewer's turn.
			m := x.marker(r.Iteration, "review")
			prompt := Expand(firstNonEmpty(rv.ReviewerPrompt, defaultReviewerPrompt), x.vars(map[string]string{"marker": m, "round": fmt.Sprint(r.Iteration), "author": last.Summary}))
			if !strings.Contains(prompt, m) {
				prompt = m + "\n" + prompt
			}
			if st.Reviewer == "" {
				dir := x.e.rt.Dir(last.Session)
				node, err := x.e.rt.Attach(ctx, r.Team, last.Session, dir, x.node(rv.Reviewer, "Reviewer", "reviewer", "", r.Name+" · reviewer"))
				if err != nil {
					return err
				}
				st.Reviewer = node.Session
				b, _ := json.Marshal(st)
				x.e.update(x.c, func(r *Run) { r.State = b })
			}
			x.e.rt.ClearReport(st.Reviewer)
			if err := x.e.rt.Prompt(ctx, st.Reviewer, prompt); err != nil {
				return err
			}
			x.addStep(Step{N: r.Iteration, Kind: "review", Name: fmt.Sprintf("review %d", r.Iteration), Session: st.Reviewer, Agent: rv.Reviewer.Agent, Model: rv.Reviewer.Model, Marker: m, Prompt: prompt})
			continue
		}
		// The author's turn (first round, or after changes were asked).
		if err := x.gate(ctx); err != nil {
			return err
		}
		n := r.Iteration + 1
		m := x.marker(n, "author")
		fb := ""
		if i >= 0 {
			fb = "The reviewer asked for changes after round " + fmt.Sprint(n-1) + ":\n" + truncate(last.Summary, 6000) + "\n\nAddress them.\n\n"
		}
		prompt := Expand(firstNonEmpty(rv.AuthorPrompt, defaultAuthorPrompt), x.vars(map[string]string{"marker": m, "round": fmt.Sprint(n), "feedback": fb}))
		if !strings.Contains(prompt, m) {
			prompt = m + "\n" + prompt
		}
		var author string
		if ai, as := x.last("author"); ai >= 0 {
			author = as.Session
			if err := x.e.rt.Prompt(ctx, author, prompt); err != nil {
				return err
			}
		} else {
			node, err := x.e.rt.NewTree(ctx, x.treeSpec(KindSingle, rv.Author, nil, prompt))
			if err != nil {
				return err
			}
			x.tree(node, "")
			author = node.Session
		}
		x.addStep(Step{N: n, Kind: "author", Name: fmt.Sprintf("author %d", n), Session: author, Agent: rv.Author.Agent, Model: rv.Author.Model, Marker: m, Prompt: prompt})
		x.bump()
	}
}

// ---- pipeline ----

func runPipeline(ctx context.Context, x *job) error {
	d := x.def()
	stages := d.Pipeline.Stages
	for {
		i, last := x.last("stage")
		if i >= 0 && last.Status == StepRunning {
			t, err := x.await(ctx, i)
			if err != nil {
				return err
			}
			status, sum := x.e.rt.Report(last.Session)
			res := firstNonEmpty(sum, t.Text)
			if status == "failed" {
				x.finishStep(i, StepFailed, "failed", res)
				return fmt.Errorf("stage %s failed: %s", last.Name, truncate(res, 300))
			}
			x.finishStep(i, StepDone, firstNonEmpty(status, "done"), res)
			continue
		}
		next := 0
		if i >= 0 {
			next = last.N // N is 1-based
		}
		if next >= len(stages) {
			x.reason = "all stages done"
			return nil
		}
		if err := x.gate(ctx); err != nil {
			return err
		}
		st := stages[next]
		m := x.marker(next+1, "stage")
		prompt := Expand(st.Prompt, x.vars(map[string]string{"stage": st.Name, "previous": firstNonEmpty(last.Summary, "(first stage)")}))
		header := fmt.Sprintf("%s\nPipeline stage %d of %d: %s.", m, next+1, len(stages), st.Name)
		if next > 0 {
			header += fmt.Sprintf(" The previous stage (%s, %s) handed over to you: its files are in your working directory and its conversation is above.", last.Name, last.Agent)
		}
		if len(stages) > 1 {
			// Each stage sees the whole goal: say which part is its own,
			// or the first stage does everything.
			names := make([]string, len(stages))
			for i, s := range stages {
				names[i] = s.Name
			}
			header += fmt.Sprintf("\nThe stages, in order: %s. Do only the %s stage's part of the goal", strings.Join(names, " → "), st.Name)
			if next+1 < len(stages) {
				header += "; leave the later stages' parts to them"
			}
			header += "."
		}
		prompt = header + "\n\n" + prompt
		r := x.run()
		var node Node
		var err error
		if i < 0 {
			node, err = x.e.rt.NewTree(ctx, x.treeSpec(KindSingle, st.Member, nil, prompt))
			if err == nil {
				x.tree(node, "")
			}
		} else {
			node, err = x.e.rt.Continue(ctx, last.Session, x.node(st.Member, st.Name, "stage", prompt, r.Name+" · "+st.Name))
			if err == nil {
				x.e.rt.Tag(r.Team, x.e.tag(r), node.Session)
				x.e.rt.Stop(context.Background(), last.Session)
			}
		}
		if err != nil {
			return err
		}
		x.addStep(Step{N: next + 1, Kind: "stage", Name: st.Name, Session: node.Session, Agent: st.Agent, Model: st.Model, Marker: m, Prompt: prompt})
		x.bump()
	}
}
