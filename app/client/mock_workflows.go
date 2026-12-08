package client

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The mock's workflows (client.Workflows): a nightly schedule, a CI-failed
// trigger, a PR watch and a loop that runs round after round, asking to go
// on when it reaches a limit (an approval of Kind "workflow_limit", as
// agentd queues them).

var _ Workflows = (*Mock)(nil)

// seedWorkflows adds the sample workflows, and the loop's and the watch's
// trees, to a seeded state.
func seedWorkflows(s *mockState, now time.Time) {
	ago := func(d time.Duration) time.Time { return now.Add(-d).UTC().Truncate(time.Second) }
	m, h, day := time.Minute, time.Hour, 24*time.Hour
	w := &s.ws
	s.wfSpecs = map[string]WorkflowSpec{}

	claude := Member{Role: RoleLead, Program: "claude", Model: "claude-sonnet-5-5", Device: "Studio Mac"}
	codex := Member{Role: RoleLead, Program: "codex", Model: "gpt-6.2-sol", Device: "Studio Mac"}

	// A nightly dependency update: each run a new single-agent tree.
	deps := WorkflowSpec{Kind: WorkflowSchedule, Title: "Nightly dependency update", Prompt: "Update dependencies, run the tests, open a PR if they pass.",
		ProjectPath: "~/Projects/Paddock", Starts: WorkflowSingle, Members: []Member{codex}, Cron: "0 3 * * *", Permission: "auto-edit"}
	s.wfSpecs["wf-deps"] = deps
	last := lastAt(now, 3).UTC()
	w.Workflows = append(w.Workflows, WorkflowInfo{ID: "wf-deps", Kind: WorkflowSchedule, ProjectID: "web", Title: deps.Title, Starts: WorkflowSingle,
		Status: StatusIdle, Cron: deps.Cron, NextRun: NextCron(deps.Cron, now), Created: ago(12 * day), CostUSD: 3.84,
		Runs: []WorkflowRun{
			{ID: "wf-deps-r3", Started: last, Ended: last.Add(14 * m), Status: StatusDone, Trigger: "cron", Summary: "PR #231: 6 packages updated, tests pass", CostUSD: 0.61},
			{ID: "wf-deps-r2", Started: last.Add(-day), Ended: last.Add(-day + 9*m), Status: StatusDone, Trigger: "cron", Summary: "Nothing to update", CostUSD: 0.12},
			{ID: "wf-deps-r1", Started: last.Add(-2 * day), Ended: last.Add(-2*day + 21*m), Status: StatusError, Trigger: "cron", Summary: "vite 7 breaks the build; left a note in the PR", CostUSD: 0.93},
		}})

	// CI failed on main → an agent fixes it.
	ci := WorkflowSpec{Kind: WorkflowTrigger, Title: "Fix CI when main fails", Prompt: "CI failed on main. Find the cause in the log, fix it, push a branch and open a PR.",
		ProjectPath: "~/Projects/platform", Starts: WorkflowSingle, Members: []Member{claude}, Trigger: &TriggerSpec{Source: "ci_failed", Filter: "main"}, Permission: "auto-edit"}
	s.wfSpecs["wf-ci"] = ci
	w.Workflows = append(w.Workflows, WorkflowInfo{ID: "wf-ci", Kind: WorkflowTrigger, ProjectID: "infra", Title: ci.Title, Starts: WorkflowSingle,
		Status: StatusIdle, Trigger: ci.Trigger, Created: ago(5 * day), CostUSD: 1.37,
		Runs: []WorkflowRun{
			{ID: "wf-ci-r2", Started: ago(26 * h), Ended: ago(25*h + 40*m), Status: StatusDone, Trigger: "CI failed: build #812", Summary: "PR #57: pin the arm64 runner image", CostUSD: 0.88},
			{ID: "wf-ci-r1", Started: ago(3 * day), Ended: ago(3*day - 12*m), Status: StatusDone, Trigger: "CI failed: build #790", Summary: "Flaky test retried; passed", CostUSD: 0.49},
		}})

	// A watch on a PR: one long-lived node.
	pr := WorkflowSpec{Kind: WorkflowWatch, Title: "Follow PR #218 to merge", ProjectPath: "~/Projects/Paddock", Members: []Member{claude}, Permission: "auto-edit",
		Watch: &WatchSpec{Target: "pr", Ref: "https://github.com/you/paddock/pull/218", OnChange: "Answer review comments and fix CI until it is merged."}}
	s.wfSpecs["wf-pr"] = pr
	w.Tasks = append(w.Tasks, Task{ID: "t-watch-pr", ProjectID: "web", Title: pr.Title, Status: StatusIdle, Branch: "paddock/passkey-signin", Template: "solo",
		Lead: "a-watch-pr", Created: ago(95 * m), Updated: ago(35 * m)})
	w.Agents = append(w.Agents, Agent{ID: "a-watch-pr", TaskID: "t-watch-pr", Name: "Watch · PR #218", Role: RoleLead, Program: "claude", ProgramName: "Claude Code",
		Icon: "claudecode", Model: "claude-sonnet-5-5", ModelIcon: "anthropic", Device: "Studio Mac", Status: StatusIdle, Mode: "edits",
		Activity: "Waiting for the next review or CI result", Branch: "paddock/passkey-signin", Turns: 4, TokensIn: 96_000, TokensOut: 6_100, CostUSD: 0.71,
		Started: ago(95 * m), Updated: ago(35 * m)})
	w.Workflows = append(w.Workflows, WorkflowInfo{ID: "wf-pr", Kind: WorkflowWatch, ProjectID: "web", Title: pr.Title, Status: StatusIdle, TaskID: "t-watch-pr",
		Watch: pr.Watch, Created: ago(95 * m), CostUSD: 0.71,
		Runs: []WorkflowRun{
			{ID: "wf-pr-r2", TaskID: "t-watch-pr", Started: ago(40 * m), Ended: ago(35 * m), Status: StatusDone, Trigger: "Review: 2 comments", Summary: "Answered both, renamed the handler", CostUSD: 0.22},
			{ID: "wf-pr-r1", TaskID: "t-watch-pr", Started: ago(80 * m), Ended: ago(72 * m), Status: StatusDone, Trigger: "CI failed", Summary: "Fixed the lint error", CostUSD: 0.31},
		}})

	// A loop: make the quota tests pass, one agent per round, chained.
	loop := WorkflowSpec{Kind: WorkflowLoop, Title: "Make the quota tests pass", Prompt: "Make go test ./internal/quota/... pass without skipping tests.",
		ProjectPath: "~/Projects/research", Members: []Member{claude}, Permission: "auto-edit",
		Loop:   &LoopSpec{Until: "tests", Command: "go test ./internal/quota/..."},
		Limits: &WorkflowLimits{MaxRounds: 5, MaxMinutes: 90, MaxCostUSD: 4}}
	s.wfSpecs["wf-loop"] = loop
	w.Tasks = append(w.Tasks, Task{ID: "t-loop", ProjectID: "paddock", Title: loop.Title, Status: StatusRunning, Branch: "paddock/quota-tests", Template: "solo",
		Lead: "a-loop-1", Progress: 0.5, Created: ago(38 * m), Updated: ago(1 * m)})
	info := WorkflowInfo{ID: "wf-loop", Kind: WorkflowLoop, ProjectID: "paddock", Title: loop.Title, Status: StatusRunning, TaskID: "t-loop",
		Loop: loop.Loop, Limits: loop.Limits, Created: ago(38 * m)}
	rounds := []struct {
		st       Status
		activity string
		cost     float64
	}{
		{StatusDone, "3 of 9 tests failing: window reset off by one hour", 0.58},
		{StatusDone, "1 of 9 failing: TestPoolRotate races", 0.66},
		{StatusRunning, "Adding a lock around the pool's cursor", 0.31},
	}
	parent := ""
	for i, r := range rounds {
		id := fmt.Sprintf("a-loop-%d", i+1)
		start := ago(time.Duration(38-12*i) * m)
		a := Agent{ID: id, TaskID: "t-loop", ParentID: parent, Name: fmt.Sprintf(zh("Round %d"), i+1), Role: RoleLead, Iteration: i + 1,
			Program: "claude", ProgramName: "Claude Code", Icon: "claudecode", Model: "claude-sonnet-5-5", ModelIcon: "anthropic", Device: "Studio Mac",
			Status: r.st, Activity: r.activity, Mode: "edits", Branch: "paddock/quota-tests", Turns: 3, TokensIn: 70_000, TokensOut: 5_000, CostUSD: r.cost,
			Started: start, Updated: start.Add(11 * m)}
		if i > 0 {
			a.Role = RoleWorker
		}
		if r.st == StatusRunning {
			a.Updated = ago(1 * m)
		}
		w.Agents = append(w.Agents, a)
		parent = id
		info.Round = i + 1
		info.CostUSD += r.cost
		run := WorkflowRun{ID: fmt.Sprintf("wf-loop-r%d", i+1), TaskID: "t-loop", Started: a.Started, Status: r.st, Summary: r.activity, CostUSD: r.cost, Trigger: "round"}
		if r.st == StatusDone {
			run.Ended = a.Updated
		}
		info.Runs = append([]WorkflowRun{run}, info.Runs...)
	}
	w.Workflows = append(w.Workflows, info)

	for i := range w.Workflows {
		tagTrees(w, &w.Workflows[i])
	}
	for _, a := range w.Agents {
		if a.TaskID == "t-loop" || a.TaskID == "t-watch-pr" {
			s.sessions[a.ID] = s.buildSession(a, now, "")
		}
	}
}

// tagTrees gives a workflow its badges and marks its trees with them.
func tagTrees(w *Workspace, wf *WorkflowInfo) {
	wf.Badges = BadgesFor(wf.Kind, false, false)
	for i := range w.Tasks {
		t := &w.Tasks[i]
		if t.ID == wf.TaskID || slices.ContainsFunc(wf.Runs, func(r WorkflowRun) bool { return r.TaskID == t.ID }) {
			t.Badges, t.Workflow = wf.Badges, wf.ID
		}
	}
}

// lastAt is the latest time at hour:00 local, today or yesterday, before now.
func lastAt(now time.Time, hour int) time.Time {
	t := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	if t.After(now) {
		t = t.AddDate(0, 0, -1)
	}
	return t
}

func (m *Mock) Workflows(ctx context.Context) ([]WorkflowInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return *clone(&m.st.ws.Workflows), nil
}

func (m *Mock) workflowLocked(id string) *WorkflowInfo {
	for i := range m.st.ws.Workflows {
		if m.st.ws.Workflows[i].ID == id {
			return &m.st.ws.Workflows[i]
		}
	}
	return nil
}

var templateOfKind = map[string]string{WorkflowSingle: "solo", WorkflowLeadWorkers: "lead-workers", WorkflowVersions: "variants", "": "solo"}

func (m *Mock) StartWorkflow(ctx context.Context, spec WorkflowSpec) (*WorkflowInfo, error) {
	if len(spec.Members) == 0 && len(spec.Stages) > 0 {
		spec.Members = spec.Stages[0].Members
	}
	if len(spec.Members) == 0 {
		return nil, fmt.Errorf("a workflow needs at least one agent")
	}
	if strings.TrimSpace(spec.ProjectPath) == "" {
		return nil, fmt.Errorf("choose a project")
	}
	now := time.Now().UTC().Truncate(time.Second)
	nt := NewTask{Title: spec.Title, Prompt: spec.Prompt, Images: spec.Images, ProjectPath: spec.ProjectPath, Branch: spec.Branch,
		Template: templateOfKind[spec.Kind], Members: spec.Members, Permission: spec.Permission}
	info := WorkflowInfo{Kind: spec.Kind, Title: nonEmpty(spec.Title, firstLine(spec.Prompt, 60)), Starts: spec.Starts, Cron: spec.Cron,
		Trigger: spec.Trigger, Watch: spec.Watch, Loop: spec.Loop, Limits: spec.Limits, Created: now}

	switch spec.Kind {
	case WorkflowSingle, WorkflowLeadWorkers, WorkflowVersions, "":
		t, err := m.CreateTask(ctx, nt)
		if err != nil {
			return nil, err
		}
		info.Kind, info.TaskID, info.ProjectID, info.Status, info.ID = nonEmpty(spec.Kind, WorkflowSingle), t.ID, t.ProjectID, StatusRunning, "wf-"+t.ID
		return &info, nil // a one-off team: nothing to keep
	case WorkflowLoop, WorkflowReview, WorkflowPipeline, WorkflowWatch:
		switch spec.Kind {
		case WorkflowLoop:
			nt.Members = spec.Members[:1]
		case WorkflowReview:
			if len(spec.Members) < 2 {
				return nil, fmt.Errorf("an implement + review loop needs an implementer and a reviewer")
			}
			nt.Members = []Member{spec.Members[0]} // the reviewer joins in its turn
		case WorkflowPipeline:
			nt.Template = "lead-workers"
		case WorkflowWatch:
			if spec.Watch == nil || strings.TrimSpace(spec.Watch.Ref) == "" {
				return nil, fmt.Errorf("say what to watch: a PR, CI run or deploy URL or id")
			}
			nt.Members = spec.Members[:1]
			nt.Title = nonEmpty(nt.Title, "Watch "+spec.Watch.Ref)
			nt.Prompt = nonEmpty(nt.Prompt, spec.Watch.OnChange)
		}
		if strings.TrimSpace(nt.Title) == "" && strings.TrimSpace(nt.Prompt) == "" {
			return nil, fmt.Errorf("describe the goal")
		}
		t, err := m.CreateTask(ctx, nt)
		if err != nil {
			return nil, err
		}
		info.TaskID, info.ProjectID, info.Status, info.Title = t.ID, t.ProjectID, StatusRunning, t.Title
		info.Runs = []WorkflowRun{{ID: "", TaskID: t.ID, Started: now, Status: StatusRunning, Trigger: "manual"}}
		if spec.Kind == WorkflowLoop || spec.Kind == WorkflowReview {
			info.Round = 1
		}
		m.mu.Lock()
		if spec.Kind == WorkflowLoop {
			if a := m.agentLocked(t.Lead); a != nil {
				a.Iteration, a.Name = 1, "Round 1"
			}
		}
		m.addWorkflowLocked(&info, spec)
		m.mu.Unlock()
	case WorkflowSchedule, WorkflowTrigger:
		if spec.Kind == WorkflowSchedule {
			if _, err := ParseCron(spec.Cron); err != nil {
				return nil, err
			}
		} else if spec.Trigger == nil || spec.Trigger.Source == "" {
			return nil, fmt.Errorf("choose the event that starts it")
		}
		if strings.TrimSpace(nt.Title) == "" && strings.TrimSpace(nt.Prompt) == "" {
			return nil, fmt.Errorf("describe what each run does")
		}
		m.mu.Lock()
		for _, p := range m.st.ws.Projects {
			if p.Path == spec.ProjectPath || p.ID == spec.ProjectPath {
				info.ProjectID = p.ID
			}
		}
		info.Status = StatusIdle
		if spec.Kind == WorkflowSchedule {
			info.NextRun = NextCron(spec.Cron, time.Now())
		}
		m.addWorkflowLocked(&info, spec)
		if spec.Trigger != nil && spec.Trigger.Source == "webhook" {
			m.workflowLocked(info.ID).WebhookURL = fmt.Sprintf("http://%s/v1/hooks/%s", nonEmpty(m.st.ws.Hub.Address, "127.0.0.1:8317"), info.ID)
			info.WebhookURL = m.workflowLocked(info.ID).WebhookURL
		}
		m.mu.Unlock()
	default:
		return nil, fmt.Errorf("unknown workflow kind %q", spec.Kind)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.notify(Change{Kind: "workspace"})
	return clone(m.workflowLocked(info.ID)), nil
}

// addWorkflowLocked gives a workflow its id, keeps its spec for later runs
// and puts it first.
func (m *Mock) addWorkflowLocked(info *WorkflowInfo, spec WorkflowSpec) {
	if m.st.wfSpecs == nil {
		m.st.wfSpecs = map[string]WorkflowSpec{}
	}
	info.ID = fmt.Sprintf("wf-new%d", len(m.st.ws.Workflows)+1)
	for i := range info.Runs {
		info.Runs[i].ID = fmt.Sprintf("%s-r%d", info.ID, len(info.Runs)-i)
	}
	m.st.wfSpecs[info.ID] = spec
	tagTrees(&m.st.ws, info)
	m.st.ws.Workflows = append([]WorkflowInfo{*info}, m.st.ws.Workflows...)
}

func (m *Mock) Pause(ctx context.Context, id string, paused bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	wf := m.workflowLocked(id)
	if wf == nil {
		return fmt.Errorf("no workflow %s", id)
	}
	wf.Paused = paused
	m.notify(Change{Kind: "workspace"})
	return nil
}

func (m *Mock) Disable(ctx context.Context, id string, disabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	wf := m.workflowLocked(id)
	if wf == nil {
		return fmt.Errorf("no workflow %s", id)
	}
	wf.Disabled = disabled
	if disabled {
		wf.NextRun = time.Time{}
		if wf.Status == StatusIdle || wf.Status == StatusRunning {
			wf.Status = StatusStopped
		}
	} else {
		wf.Status = StatusIdle
		if wf.Cron != "" {
			wf.NextRun = NextCron(wf.Cron, time.Now())
		}
	}
	m.notify(Change{Kind: "workspace"})
	return nil
}

// RunNow starts a schedule's or trigger's run (a new tree), checks a watch
// now, or starts a loop's next round.
func (m *Mock) RunNow(ctx context.Context, id string) error {
	m.mu.Lock()
	wf := m.workflowLocked(id)
	if wf == nil {
		m.mu.Unlock()
		return fmt.Errorf("no workflow %s", id)
	}
	if wf.Disabled {
		m.mu.Unlock()
		return fmt.Errorf("%s is disabled", wf.Title)
	}
	spec, kind := m.st.wfSpecs[id], wf.Kind
	switch kind {
	case WorkflowLoop, WorkflowReview:
		err := m.nextRoundLocked(wf, time.Now().UTC().Truncate(time.Second))
		m.notify(Change{Kind: "workspace"})
		m.mu.Unlock()
		return err
	case WorkflowWatch, WorkflowPipeline:
		wf.Runs = append([]WorkflowRun{{ID: fmt.Sprintf("%s-r%d", id, len(wf.Runs)+1), TaskID: wf.TaskID, Started: time.Now().UTC().Truncate(time.Second),
			Status: StatusDone, Trigger: "manual", Summary: "Checked: no change"}}, wf.Runs...)
		m.notify(Change{Kind: "workspace"})
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()
	nt := NewTask{Title: spec.Title, Prompt: spec.Prompt, ProjectPath: spec.ProjectPath, Branch: spec.Branch, Template: templateOfKind[spec.Starts],
		Members: spec.Members, Permission: spec.Permission}
	t, err := m.CreateTask(ctx, nt)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if wf = m.workflowLocked(id); wf != nil {
		wf.TaskID, wf.Status = t.ID, StatusRunning
		wf.Runs = append([]WorkflowRun{{ID: fmt.Sprintf("%s-r%d", id, len(wf.Runs)+1), TaskID: t.ID, Started: t.Created, Status: StatusRunning, Trigger: "manual"}}, wf.Runs...)
		tagTrees(&m.st.ws, wf)
	}
	m.notify(Change{Kind: "workspace"})
	return nil
}

// limitMsg is a limit's question in the sample's language.
func limitMsg(en, zh string) string {
	if Language == "zh" {
		return zh
	}
	return en
}

// limitHit says which of a loop's limits it reached, or nil.
func limitHit(wf *WorkflowInfo, now time.Time) *LimitInfo {
	l := wf.Limits
	li := &LimitInfo{Run: wf.ID, RunName: wf.Title, Kind: wf.Kind}
	switch {
	case l == nil:
		return nil
	case l.MaxRounds > 0 && wf.Round >= l.MaxRounds:
		li.Limit, li.Used, li.Max = "iterations", float64(wf.Round), float64(l.MaxRounds)
		li.Message = limitMsg(fmt.Sprintf("The loop reached its limit of %d rounds. Go on?", l.MaxRounds),
			fmt.Sprintf("循环已到 %d 轮上限，继续？", l.MaxRounds))
	case l.MaxCostUSD > 0 && wf.CostUSD >= l.MaxCostUSD:
		li.Limit, li.Used, li.Max = "cost", wf.CostUSD, l.MaxCostUSD
		li.Message = limitMsg(fmt.Sprintf("It has spent $%.2f, its limit of $%.2f. Go on?", wf.CostUSD, l.MaxCostUSD),
			fmt.Sprintf("已花费 $%.2f，到了 $%.2f 的上限，继续？", wf.CostUSD, l.MaxCostUSD))
	case l.MaxMinutes > 0 && now.Sub(wf.Created) >= time.Duration(l.MaxMinutes)*time.Minute:
		li.Limit, li.Used, li.Max = "duration", now.Sub(wf.Created).Seconds(), float64(l.MaxMinutes*60)
		li.Message = limitMsg(fmt.Sprintf("It has run %d minutes, its time limit. Go on?", l.MaxMinutes),
			fmt.Sprintf("已运行 %d 分钟，到了时长上限，继续？", l.MaxMinutes))
	default:
		return nil
	}
	return li
}

// nextRoundLocked ends a loop's current round and starts the next, chained
// to it, unless a limit is reached: then it stops and asks.
func (m *Mock) nextRoundLocked(wf *WorkflowInfo, now time.Time) error {
	if wf.Status == StatusWaiting {
		return fmt.Errorf("%s is waiting for you to continue or stop", wf.Title)
	}
	var cur *Agent
	for i := range m.st.ws.Agents {
		a := &m.st.ws.Agents[i]
		if a.TaskID == wf.TaskID && (cur == nil || a.Iteration > cur.Iteration) {
			cur = a
		}
	}
	if cur == nil {
		return fmt.Errorf("%s has no rounds", wf.Title)
	}
	if cur.Status == StatusRunning || cur.Status == StatusStarting {
		cur.Status, cur.Activity, cur.Updated = StatusDone, fmt.Sprintf(zh("Round %d done: tests still failing"), max(cur.Iteration, 1)), now
		if len(wf.Runs) > 0 && wf.Runs[0].Status == StatusRunning {
			wf.Runs[0].Status, wf.Runs[0].Ended, wf.Runs[0].Summary = StatusDone, now, cur.Activity
		}
	}
	if li := limitHit(wf, now); li != nil {
		wf.Status = StatusWaiting
		if t := m.taskLocked(wf.TaskID); t != nil {
			t.Status = StatusWaiting
		}
		cur.Status, cur.Activity = StatusWaiting, li.Message
		m.st.ws.Approvals = append(m.st.ws.Approvals, Approval{ID: "ap-" + wf.ID + "-" + strconv.Itoa(wf.Round), SessionID: cur.ID, TaskID: wf.TaskID,
			Agent: wf.Title, Icon: cur.Icon, Kind: "workflow_limit", Title: li.Message, Limit: li, Created: now,
			Options: []ApprovalOption{{ID: "continue", Name: "继续", Kind: "allow_once"}, {ID: "stop", Name: "停止", Kind: "reject_once"}}})
		return nil
	}
	wf.Round++
	n := *cur
	n.ID = fmt.Sprintf("%s-round%d", wf.TaskID, wf.Round)
	n.ParentID, n.Iteration, n.Name, n.Role = cur.ID, wf.Round, fmt.Sprintf(zh("Round %d"), wf.Round), RoleWorker
	n.Status, n.Activity, n.Turns, n.TokensIn, n.TokensOut, n.CostUSD, n.Started, n.Updated, n.Timeline = StatusRunning, "Reading the last round's notes and test output", 0, 0, 0, 0, now, now, nil
	if wf.Kind == WorkflowReview {
		// Turns alternate: odd rounds the implementer, even the reviewer.
		spec := m.st.wfSpecs[wf.ID]
		if len(spec.Members) > 1 {
			mem := spec.Members[(wf.Round+1)%2]
			n.Program, n.Model, n.Name = mem.Program, mem.Model, map[bool]string{true: "Review", false: "Fix"}[wf.Round%2 == 0]+fmt.Sprintf(" %d", wf.Round/2+wf.Round%2)
			n.ProgramName, n.Icon = mem.Program, mem.Program
			for _, p := range m.st.ws.Programs {
				if p.ID == mem.Program {
					n.ProgramName, n.Icon = p.Name, p.Icon
				}
			}
		}
	}
	m.st.ws.Agents = append(m.st.ws.Agents, n)
	m.st.sessions[n.ID] = &SessionDetail{Agent: n, Items: []Item{{ID: n.ID + "-1", Kind: "user", Time: now, Text: fmt.Sprintf(zh("Round %d. Go on from where round %d stopped."), wf.Round, cur.Iteration)}}, Busy: true}
	if t := m.taskLocked(wf.TaskID); t != nil {
		t.Status, t.Updated = StatusRunning, now
	}
	wf.Status = StatusRunning
	wf.Runs = append([]WorkflowRun{{ID: fmt.Sprintf("%s-r%d", wf.ID, wf.Round), TaskID: wf.TaskID, Started: now, Status: StatusRunning, Trigger: "round"}}, wf.Runs...)
	return nil
}

// continueLoopLocked answers a "workflow_limit" approval: go on with room for as
// many rounds (or as much time or cost) again, or stop the loop.
func (m *Mock) continueLoopLocked(ap Approval, goOn bool) {
	var wf *WorkflowInfo
	for i := range m.st.ws.Workflows {
		if m.st.ws.Workflows[i].TaskID == ap.TaskID && m.st.ws.Workflows[i].Status == StatusWaiting {
			wf = &m.st.ws.Workflows[i]
		}
	}
	if wf == nil {
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	if a := m.agentLocked(ap.SessionID); a != nil {
		a.Status, a.Activity = StatusDone, map[bool]string{true: "Continued by you", false: "Stopped by you"}[goOn]
	}
	if !goOn {
		wf.Status = StatusStopped
		if t := m.taskLocked(wf.TaskID); t != nil {
			t.Status = StatusStopped
		}
		return
	}
	if l := wf.Limits; l != nil {
		if l.MaxRounds > 0 && wf.Round >= l.MaxRounds {
			l.MaxRounds += max(l.MaxRounds/2, 1)
		}
		if l.MaxCostUSD > 0 && wf.CostUSD >= l.MaxCostUSD {
			l.MaxCostUSD *= 1.5
		}
		if l.MaxMinutes > 0 && now.Sub(wf.Created) >= time.Duration(l.MaxMinutes)*time.Minute {
			l.MaxMinutes += max(l.MaxMinutes/2, 10)
		}
	}
	wf.Status = StatusRunning
	_ = m.nextRoundLocked(wf, now)
}

// stepWorkflowsLocked moves the mock's workflows along on its clock:
// running loops start their next round now and then.
func (m *Mock) stepWorkflowsLocked(now time.Time) {
	if m.tick%5 != 0 {
		return
	}
	for i := range m.st.ws.Workflows {
		wf := &m.st.ws.Workflows[i]
		if (wf.Kind == WorkflowLoop || wf.Kind == WorkflowReview) && wf.Status == StatusRunning && !wf.Paused && !wf.Disabled {
			_ = m.nextRoundLocked(wf, now)
		}
		if wf.Cron != "" && !wf.Paused && !wf.Disabled && !wf.NextRun.IsZero() && now.After(wf.NextRun) {
			wf.NextRun = NextCron(wf.Cron, now)
		}
	}
}

// ── cron ──────────────────────────────────────────────────

// Cron is a parsed five-field cron expression: minute hour day month weekday.
type Cron struct{ fields [5][]bool }

var cronBounds = [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}

// ParseCron parses "m h dom mon dow" with *, lists, ranges and steps
// (7 is Sunday too).
func ParseCron(s string) (*Cron, error) {
	parts := strings.Fields(s)
	if len(parts) != 5 {
		return nil, fmt.Errorf("a cron expression has 5 fields, not %d", len(parts))
	}
	c := &Cron{}
	for f, part := range parts {
		lo, hi := cronBounds[f][0], cronBounds[f][1]
		set := make([]bool, hi+2)
		for _, item := range strings.Split(part, ",") {
			step := 1
			if r, st, ok := strings.Cut(item, "/"); ok {
				n, err := strconv.Atoi(st)
				if err != nil || n < 1 {
					return nil, fmt.Errorf("bad step in %q", item)
				}
				item, step = r, n
			}
			a, b := lo, hi
			if item != "*" {
				x, y, isRange := strings.Cut(item, "-")
				var err1, err2 error
				a, err1 = strconv.Atoi(x)
				b, err2 = a, nil
				if isRange {
					b, err2 = strconv.Atoi(y)
				} else if step > 1 {
					b = hi
				}
				if err1 != nil || err2 != nil || a < lo || b > hi+boolInt(f == 4) || a > b {
					return nil, fmt.Errorf("bad value %q in field %d", item, f+1)
				}
			}
			for v := a; v <= b; v += step {
				set[v] = true
			}
		}
		if f == 4 && set[7] {
			set[0] = true
		}
		c.fields[f] = set
	}
	return c, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Next is the first time after t that the expression matches; zero if none
// within a year. Day of month and weekday combine as cron does: either
// matches when both are restricted.
func (c *Cron) Next(t time.Time) time.Time {
	t = t.Truncate(time.Minute).Add(time.Minute)
	domAll, dowAll := !slices.Contains(c.fields[2][1:32], false), !slices.Contains(c.fields[4][0:7], false)
	for end := t.AddDate(1, 0, 0); t.Before(end); {
		if !c.fields[3][int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
			continue
		}
		dom, dow := c.fields[2][t.Day()], c.fields[4][int(t.Weekday())]
		day := dom && dow
		if !domAll && !dowAll {
			day = dom || dow
		}
		if !day {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !c.fields[1][t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, t.Location())
			continue
		}
		if !c.fields[0][t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}

// NextCron is the next run of a cron expression after t, in UTC; zero if
// the expression is bad.
func NextCron(expr string, t time.Time) time.Time {
	c, err := ParseCron(expr)
	if err != nil {
		return time.Time{}
	}
	return c.Next(t).UTC()
}
