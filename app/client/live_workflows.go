package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Workflows on agentd's workflow engine (docs/PLAN.md §11): runs through
// /v1/workflows, rules (what schedules, triggers and watches became)
// through /v1/workflows/rules (live_autorules.go). WorkflowInfo ids carry
// what they are: "r:" a run, "u:" a rule.

var _ Workflows = (*Live)(nil)

// The engine's JSON, as far as the client reads it (the client does not
// link internal/workflow).
type (
	wfMember struct {
		Agent  string `json:"agent"`
		Model  string `json:"model,omitempty"`
		Mode   string `json:"mode,omitempty"`
		Name   string `json:"name,omitempty"`
		Role   string `json:"role,omitempty"`
		Device string `json:"device,omitempty"`
	}
	wfLimits struct {
		MaxIterations int     `json:"max_iterations,omitempty"`
		MaxDuration   string  `json:"max_duration,omitempty"`
		MaxCost       float64 `json:"max_cost,omitempty"`
	}
	wfStage struct {
		Name string `json:"name"`
		wfMember
		Prompt string `json:"prompt,omitempty"`
	}
	wfLoop struct {
		Stop struct {
			Kind     string `json:"kind"`
			Command  string `json:"command,omitempty"`
			Criteria string `json:"criteria,omitempty"`
		} `json:"stop"`
	}
	wfReview struct {
		Author    wfMember `json:"author"`
		Reviewer  wfMember `json:"reviewer"`
		MaxRounds int      `json:"max_rounds,omitempty"`
	}
	wfPipeline struct {
		Stages []wfStage `json:"stages"`
	}
	wfWatch struct {
		Source  string   `json:"source"`
		Repo    string   `json:"repo,omitempty"`
		PR      int      `json:"pr,omitempty"`
		Ref     string   `json:"ref,omitempty"`
		Command string   `json:"command,omitempty"`
		Helper  wfMember `json:"helper"`
		Prompt  string   `json:"helper_prompt,omitempty"`
	}
	wfDefinition struct {
		Kind        string      `json:"kind"`
		Name        string      `json:"name,omitempty"`
		Lead        wfMember    `json:"lead,omitempty"`
		Workers     []wfMember  `json:"workers,omitempty"`
		Loop        *wfLoop     `json:"loop,omitempty"`
		Review      *wfReview   `json:"review,omitempty"`
		Pipeline    *wfPipeline `json:"pipeline,omitempty"`
		Watch       *wfWatch    `json:"watch,omitempty"`
		Limits      wfLimits    `json:"limits,omitempty"`
		Mode        string      `json:"mode,omitempty"` // every agent's permission mode, unless its member has one
		AutoApprove bool        `json:"auto_approve,omitempty"`
	}
	wfStart struct {
		Definition *wfDefinition `json:"definition"`
		Project    string        `json:"project,omitempty"`
		Dir        string        `json:"dir,omitempty"`
		Goal       string        `json:"goal,omitempty"`
		Title      string        `json:"title,omitempty"`
	}
	wfAsk struct {
		ID      string `json:"id"`
		Session string `json:"session"`
		Type    string `json:"type"`
		Kind    string `json:"kind,omitempty"`
		Title   string `json:"title,omitempty"`
	}
	wfStep struct {
		Session string     `json:"session,omitempty"`
		Status  string     `json:"status"`
		Summary string     `json:"summary,omitempty"`
		Cost    float64    `json:"cost,omitempty"`
		Started time.Time  `json:"started"`
		Ended   *time.Time `json:"ended,omitempty"`
	}
	wfRun struct {
		ID        string     `json:"id"`
		Kind      string     `json:"kind"`
		Name      string     `json:"name"`
		Badges    []string   `json:"badges,omitempty"`
		Project   string     `json:"project,omitempty"`
		Dir       string     `json:"dir,omitempty"`
		Status    string     `json:"status"`
		Reason    string     `json:"reason,omitempty"`
		Team      string     `json:"team,omitempty"`
		Rule      string     `json:"rule,omitempty"`
		Limits    wfLimits   `json:"limits"`
		Iteration int        `json:"iteration"`
		Steps     []wfStep   `json:"steps"`
		Asking    []wfAsk    `json:"asking,omitempty"` // approval items its agents wait on a person for
		Cost      float64    `json:"cost"`
		Started   time.Time  `json:"started"`
		Ended     *time.Time `json:"ended,omitempty"`
	}
	wfPending struct {
		ID      string  `json:"id"`
		Run     string  `json:"run"`
		RunName string  `json:"run_name"`
		Kind    string  `json:"kind"`
		Limit   string  `json:"limit"`
		Used    float64 `json:"used"`
		Max     float64 `json:"max"`
		Message string  `json:"message"`
	}
	wfBoard struct {
		Rules     []wfRule    `json:"rules"`
		Approvals []wfPending `json:"approvals"`
	}
)

// projectOf is the live workspace's project id for a directory.
func projectOf(dir string) string {
	if dir == "" {
		return ""
	}
	return "p:" + dir
}

func (a *Agentd) workflowBoard(ctx context.Context) (wfBoard, []wfRun, error) {
	var b wfBoard
	if err := a.do(ctx, http.MethodGet, "/v1/workflows/board", nil, &b); err != nil {
		return b, nil, err
	}
	var runs []wfRun
	err := a.do(ctx, http.MethodGet, "/v1/workflows/runs?limit=100", nil, &runs)
	return b, runs, err
}

// workflowApprovals are the pending limit items with their numbers.
func (a *Agentd) workflowApprovals(ctx context.Context) (map[string]LimitInfo, error) {
	var list []wfPending
	if err := a.do(ctx, http.MethodGet, "/v1/workflows/approvals", nil, &list); err != nil {
		return nil, err
	}
	out := map[string]LimitInfo{}
	for _, p := range list {
		out[p.ID] = LimitInfo{Run: "r:" + p.Run, RunName: p.RunName, Kind: p.Kind, Limit: p.Limit, Used: p.Used, Max: p.Max, Message: p.Message}
	}
	return out, nil
}

func runStatus(s string) Status {
	switch s {
	case "running":
		return StatusRunning
	case "waiting":
		return StatusWaiting
	case "paused":
		return StatusIdle
	case "failed":
		return StatusError
	case "done":
		return StatusDone
	}
	return StatusStopped
}

// asking is what a run that is running waits on a person for, said as a
// summary ("" when nothing): its agents' approval items.
func asking(r wfRun, session string) string {
	if r.Status != "running" {
		return ""
	}
	var titles []string
	for _, a := range r.Asking {
		if session == "" || a.Session == session {
			titles = append(titles, nonEmpty(a.Title, a.Kind, a.Type))
		}
	}
	switch len(titles) {
	case 0:
		return ""
	case 1:
		return "Waiting for approval: " + titles[0]
	}
	return fmt.Sprintf("Waiting for %d approvals: %s", len(titles), strings.Join(titles, "; "))
}

func runOf(r wfRun) WorkflowRun {
	out := WorkflowRun{ID: r.ID, TaskID: r.Team, Started: r.Started, Status: runStatus(r.Status), CostUSD: r.Cost, Summary: r.Reason}
	if r.Ended != nil {
		out.Ended = *r.Ended
	}
	if n := len(r.Steps); n > 0 && (out.Summary == "" || r.Status == "done") && r.Steps[n-1].Summary != "" {
		out.Summary = r.Steps[n-1].Summary // what the agent said beats "done"
	}
	if w := asking(r, ""); w != "" {
		out.Status, out.Summary = StatusWaiting, w
	}
	if r.Rule != "" {
		out.Trigger = "rule"
	}
	return out
}

func limitsOf(l wfLimits) *WorkflowLimits {
	d, _ := time.ParseDuration(l.MaxDuration)
	if l.MaxIterations == 0 && d == 0 && l.MaxCost == 0 {
		return nil
	}
	return &WorkflowLimits{MaxRounds: l.MaxIterations, MaxMinutes: int(d.Minutes()), MaxCostUSD: l.MaxCost}
}

func (l *Live) Workflows(ctx context.Context) ([]WorkflowInfo, error) {
	b, runs, err := l.agentd.workflowBoard(ctx)
	if err != nil {
		return nil, err
	}
	var out []WorkflowInfo
	byRule := map[string][]WorkflowRun{}
	for _, r := range runs { // newest first
		if r.Rule != "" {
			byRule[r.Rule] = append(byRule[r.Rule], runOf(r))
		}
	}
	for _, x := range b.Rules {
		out = append(out, l.ruleInfo(x, byRule[x.ID]))
	}
	// Runs that keep going on their own: loops, review loops, pipelines,
	// watches, while they are not over.
	for _, r := range runs {
		if r.Rule != "" {
			continue
		}
		switch r.Kind {
		case WorkflowLoop, WorkflowReview, WorkflowPipeline, WorkflowWatch:
		default:
			continue
		}
		st := runStatus(r.Status)
		if (st == StatusDone || st == StatusStopped || st == StatusError) && r.Ended != nil && time.Since(*r.Ended) > 24*time.Hour {
			continue
		}
		if asking(r, "") != "" {
			st = StatusWaiting
		}
		info := WorkflowInfo{ID: "r:" + r.ID, Kind: r.Kind, ProjectID: projectOf(nonEmpty(r.Dir, r.Project)), Title: r.Name, Badges: r.Badges,
			Status: st, TaskID: r.Team, Round: r.Iteration, CostUSD: r.Cost, Limits: limitsOf(r.Limits), Paused: r.Status == "paused", Created: r.Started}
		for i := len(r.Steps) - 1; i >= 0 && len(info.Runs) < 10; i-- {
			s := r.Steps[i]
			wr := WorkflowRun{ID: fmt.Sprintf("%s-%d", r.ID, i+1), TaskID: r.Team, Started: s.Started, Status: runStatus(s.Status), Summary: s.Summary, CostUSD: s.Cost, Trigger: "round"}
			if s.Ended != nil {
				wr.Ended = *s.Ended
			}
			on := s.Session
			if i == len(r.Steps)-1 {
				on = "" // the newest step also waits on its workers' items
			}
			if w := asking(r, on); w != "" && s.Status == "running" {
				wr.Status, wr.Summary = StatusWaiting, w
			}
			info.Runs = append(info.Runs, wr)
		}
		out = append(out, info)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, nil
}

func firstN[T any](s []T, n int) []T {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ruleInfo is a rule as the board's badges and controls show it: a
// schedule, a trigger (an event) or a watch.
func (l *Live) ruleInfo(x wfRule, runs []WorkflowRun) WorkflowInfo {
	r := l.autoRuleOf(x)
	info := WorkflowInfo{ID: "u:" + x.ID, Kind: WorkflowTrigger, ProjectID: projectOf(r.Where.Dir), Title: nonEmpty(x.Name, firstLine(x.What.Text, 60)),
		Status: StatusIdle, Paused: x.Disabled, Created: x.Created, Runs: firstN(runs, 10), Starts: r.Where.Shape}
	switch x.When.Kind {
	case WhenSchedule:
		info.Kind, info.Cron = WorkflowSchedule, x.When.Cron
		if x.NextRun != nil && !x.Disabled {
			info.NextRun = *x.NextRun
		}
	case WhenWatch:
		info.Kind = WorkflowWatch
		info.Watch = &WatchSpec{Target: x.When.Source, Ref: nonEmpty(x.When.Ref, x.When.Command), OnChange: x.What.Text}
		if x.When.Source == "pr" {
			info.Watch.Ref = "#" + strconv.Itoa(x.When.PR)
		}
	default:
		info.Trigger = &TriggerSpec{Source: whenSource(x.When), Filter: nonEmpty(x.When.Branch, strings.Join(x.When.Patterns, " "))}
		if x.When.Kind == WhenWebhook {
			info.WebhookURL = l.agentd.url("/v1/hooks/" + x.ID + "?token=" + url.QueryEscape(x.When.Token))
		}
	}
	info.Badges = BadgesFor(info.Kind, false, false)
	if len(info.Runs) > 0 && (info.Runs[0].Status == StatusRunning || info.Runs[0].Status == StatusWaiting) {
		info.Status, info.TaskID = info.Runs[0].Status, info.Runs[0].TaskID
	}
	return info
}

// whenSource is the event of a rule's WHEN as the trigger badges name
// them.
func whenSource(w AutoWhen) string {
	switch w.Kind {
	case WhenGit:
		return "push"
	case WhenFiles:
		return "file_change"
	case WhenGitHub:
		if len(w.Events) == 1 && w.Events[0] == "pr_opened" {
			return "pr"
		}
		return "ci_failed"
	}
	return w.Kind
}

func (l *Live) memberOf(m Member) wfMember {
	return wfMember{Agent: m.Program, Model: m.Model, Mode: m.Mode, Role: string(m.Role), Device: l.nodeName(m.Device)}
}

// definitionOf turns the page's spec into the engine's definition of what
// to run (for a schedule or trigger: what each run starts).
func (l *Live) definitionOf(spec WorkflowSpec) (*wfDefinition, error) {
	kind := spec.Kind
	if kind == WorkflowSchedule || kind == WorkflowTrigger {
		kind = nonEmpty(spec.Starts, WorkflowSingle)
	}
	if len(spec.Members) == 0 && len(spec.Stages) == 0 {
		return nil, fmt.Errorf("a workflow needs at least one agent")
	}
	d := &wfDefinition{Kind: kind, Name: spec.Title, Mode: runMode(spec.Permission), AutoApprove: spec.Permission == "full-auto"}
	if len(spec.Members) > 0 {
		d.Lead = l.memberOf(spec.Members[0])
		for _, m := range spec.Members[1:] {
			d.Workers = append(d.Workers, l.memberOf(m))
		}
	}
	if l := spec.Limits; l != nil {
		d.Limits = wfLimits{MaxIterations: l.MaxRounds, MaxCost: l.MaxCostUSD}
		if l.MaxMinutes > 0 {
			d.Limits.MaxDuration = (time.Duration(l.MaxMinutes) * time.Minute).String()
		}
	}
	switch kind {
	case WorkflowLoop:
		// A loop is a goal now (the Hub's session goal).
		d.Kind, d.Workers = "goal", nil
	case WorkflowReview:
		if len(spec.Members) < 2 {
			return nil, fmt.Errorf("an implement + review loop needs an implementer and a reviewer")
		}
		d.Review = &wfReview{Author: l.memberOf(spec.Members[0]), Reviewer: l.memberOf(spec.Members[1])}
		if spec.Limits != nil {
			d.Review.MaxRounds = spec.Limits.MaxRounds
		}
		d.Workers = nil
	case WorkflowPipeline:
		d.Pipeline = &wfPipeline{}
		for _, s := range spec.Stages {
			if len(s.Members) == 0 {
				continue
			}
			d.Pipeline.Stages = append(d.Pipeline.Stages, wfStage{Name: s.Name, wfMember: l.memberOf(s.Members[0])})
		}
		if len(d.Pipeline.Stages) > 0 {
			d.Lead = d.Pipeline.Stages[0].wfMember
		}
		d.Workers = nil
	case WorkflowWatch:
		if spec.Watch == nil {
			return nil, fmt.Errorf("say what to watch: a PR, CI run or deploy")
		}
		w := &wfWatch{Source: spec.Watch.Target, Helper: d.Lead, Prompt: spec.Watch.OnChange}
		ref := strings.TrimSpace(spec.Watch.Ref)
		switch w.Source {
		case "pr":
			w.Repo, w.PR = parsePR(ref)
			if w.PR == 0 {
				return nil, fmt.Errorf("give the pull request: its URL or number")
			}
		case "ci":
			w.Ref = ref
		case "deploy":
			w.Command = ref
		}
		if w.Prompt != "" {
			w.Prompt += "\n\n{{event}}"
		}
		d.Watch = w
		d.Workers = nil
	}
	return d, nil
}

// runMode is the permission mode a workflow's agents run in for the form's
// permission choice: ask (edits and commands wait for a person), auto-edit
// (edits inside the workspace go ahead, commands ask); full auto is
// auto_approve, on top of the agents' default mode.
func runMode(permission string) string {
	switch permission {
	case "ask":
		return "ask"
	case "auto-edit":
		return "edit"
	}
	return ""
}

// parsePR reads "https://github.com/o/r/pull/12", "o/r#12" or "12".
func parsePR(s string) (repo string, n int) {
	s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "github.com/"), "/")
	if i := strings.Index(s, "/pull/"); i >= 0 {
		repo, s = s[:i], s[i+6:]
	} else if i := strings.LastIndex(s, "#"); i >= 0 {
		repo, s = s[:i], s[i+1:]
	}
	fmt.Sscanf(s, "%d", &n)
	return repo, n
}

func (l *Live) StartWorkflow(ctx context.Context, spec WorkflowSpec) (*WorkflowInfo, error) {
	if strings.TrimSpace(spec.ProjectPath) == "" {
		return nil, fmt.Errorf("choose a project")
	}
	def, err := l.definitionOf(spec)
	if err != nil {
		return nil, err
	}
	name := nonEmpty(spec.Title, firstLine(spec.Prompt, 60))
	switch spec.Kind {
	case WorkflowSchedule, WorkflowTrigger, WorkflowWatch:
		// What starts by itself is a rule.
		r, err := ruleFromSpec(spec)
		if err != nil {
			return nil, err
		}
		r.Name = name
		x, err := l.wireOf(r)
		if err != nil {
			return nil, err
		}
		x.Where.Definition, _ = json.Marshal(def)
		var out wfRule
		if err := l.agentd.do(ctx, http.MethodPost, rulesPath, x, &out); err != nil {
			return nil, oldHub(err)
		}
		l.notify(Change{Kind: "workspace"})
		info := l.ruleInfo(out, nil)
		return &info, nil
	}
	defer l.notify(Change{Kind: "workspace"})
	goal := spec.Prompt
	var r wfRun
	if err := l.agentd.do(ctx, http.MethodPost, "/v1/workflows/start", wfStart{Definition: def, Dir: spec.ProjectPath, Goal: goal, Title: spec.Title}, &r); err != nil {
		return nil, err
	}
	return &WorkflowInfo{ID: "r:" + r.ID, Kind: r.Kind, Title: r.Name, Badges: r.Badges, Status: runStatus(r.Status), TaskID: r.Team, Created: r.Started}, nil
}

// ruleFromSpec is the rule a schedule, trigger or watch of the start page
// makes: a new team in the project each time, the prompt its task.
func ruleFromSpec(spec WorkflowSpec) (AutoRule, error) {
	r := AutoRule{Where: AutoWhere{Shape: nonEmpty(spec.Starts, WorkflowSingle), Dir: spec.ProjectPath, Members: spec.Members, Permission: spec.Permission},
		What: AutoWhat{Do: DoTask, Text: spec.Prompt}}
	switch spec.Kind {
	case WorkflowSchedule:
		r.When = AutoWhen{Kind: WhenSchedule, Cron: spec.Cron, TZ: spec.TZ, Missed: spec.Missed}
		if r.When.Missed == "" && spec.CatchUp {
			r.When.Missed = "once"
		}
	case WorkflowTrigger:
		if spec.Trigger == nil {
			return r, fmt.Errorf("choose the event that starts it")
		}
		f := strings.TrimSpace(spec.Trigger.Filter)
		switch spec.Trigger.Source {
		case "push":
			r.When = AutoWhen{Kind: WhenGit, Branch: f}
		case "pr":
			r.When = AutoWhen{Kind: WhenGitHub, Events: []string{"pr_opened"}}
		case "ci_failed":
			r.When = AutoWhen{Kind: WhenGitHub, Events: []string{"ci_failed"}, Branch: f}
		case "file_change":
			r.When = AutoWhen{Kind: WhenFiles, Patterns: strings.Fields(f)}
		case "webhook":
			r.When = AutoWhen{Kind: WhenWebhook}
		default:
			return r, fmt.Errorf("unknown event %q", spec.Trigger.Source)
		}
	case WorkflowWatch:
		if spec.Watch == nil {
			return r, fmt.Errorf("say what to watch: a PR, CI run or deploy")
		}
		ref := strings.TrimSpace(spec.Watch.Ref)
		r.When = AutoWhen{Kind: WhenWatch, Source: spec.Watch.Target}
		switch r.When.Source {
		case "pr":
			r.When.Repo, r.When.PR = parsePR(ref)
			if r.When.PR == 0 {
				return r, fmt.Errorf("give the pull request: its URL or number")
			}
		case "ci":
			r.When.Ref = ref
		case "deploy":
			r.When.Command = ref
		}
		r.What.Text = nonEmpty(spec.Watch.OnChange, spec.Prompt)
	}
	return r, nil
}

// split reads a WorkflowInfo id.
func splitWorkflowID(id string) (kind, raw string, err error) {
	k, raw, ok := strings.Cut(id, ":")
	if !ok || raw == "" {
		return "", "", fmt.Errorf("no workflow %s", id)
	}
	switch k {
	case "r":
		return "runs", raw, nil
	case "u":
		return "rules", raw, nil
	}
	return "", "", fmt.Errorf("no workflow %s", id)
}

func (l *Live) workflowAction(ctx context.Context, id string, act func(kind, raw string) (string, any)) error {
	kind, raw, err := splitWorkflowID(id)
	if err != nil {
		return err
	}
	path, body := act(kind, raw)
	if err := l.agentd.do(ctx, http.MethodPost, path, body, nil); err != nil {
		return err
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

func base(kind, raw string) string {
	if kind == "runs" {
		return "/v1/workflows/runs/" + url.PathEscape(raw)
	}
	return rulesPath + "/" + url.PathEscape(raw)
}

// Pause pauses or resumes a run; a rule is turned off or on.
func (l *Live) Pause(ctx context.Context, id string, paused bool) error {
	return l.workflowAction(ctx, id, func(kind, raw string) (string, any) {
		if kind == "rules" {
			return base(kind, raw) + map[bool]string{true: "/disable", false: "/enable"}[paused], struct{}{}
		}
		return base(kind, raw) + map[bool]string{true: "/pause", false: "/resume"}[paused], struct{}{}
	})
}

// RunNow runs a rule now, or resumes a run.
func (l *Live) RunNow(ctx context.Context, id string) error {
	return l.workflowAction(ctx, id, func(kind, raw string) (string, any) {
		if kind == "rules" {
			return base(kind, raw) + "/run", struct{}{}
		}
		return base(kind, raw) + "/resume", struct{}{}
	})
}

// Disable stops a run for good; a rule is turned off (or on).
func (l *Live) Disable(ctx context.Context, id string, disabled bool) error {
	return l.workflowAction(ctx, id, func(kind, raw string) (string, any) {
		if kind == "runs" {
			return base(kind, raw) + map[bool]string{true: "/stop", false: "/resume"}[disabled], struct{}{}
		}
		return base(kind, raw) + map[bool]string{true: "/disable", false: "/enable"}[disabled], struct{}{}
	})
}
