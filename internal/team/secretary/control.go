package secretary

// The Secretary as central control (秘书总控, 0.0.22): it drives the
// person's goals (goals.go). To choose the work it reads what
// there is to run it on: the agent programs and models (models), the
// accounts and what is left on each (accounts: the quota pool, and each
// vendor's own accounts as direct sessions take them), and the reports
// (list_reports). Everything it would change is a proposal in the one
// queue (queue.go), a step of a work proposal like a retry:
//
//	propose_team      start a team in a project (a template, or members with program and model) on a task
//	propose_delegate  give a task to an agent that is there
//	propose_goal      set or clear an agent's own goal
//	propose_accept    accept a done report
//	propose_merge     merge agents' work into one branch
//
// Each step keeps what it acts on as it was (its fingerprint); a confirm
// of one that moved on does nothing and says why. The person confirms
// each, except what they let the Secretary do on its own in Settings ›
// 秘书: a standing grant per kind, with a daily allowance (StandingGrant).
// A grant answers the queue's item like the person would, through
// agentd.AnswerPolicy (agentd.ByGrant), which only ever lets it confirm
// what the Secretary's row of the grants table says may be granted; every
// run is logged (GrantedAction) and shown as a 已处理 line. Dangerous
// approvals and mode requests are never in a proposal, granted or not.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"paddock/internal/team"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// controlSteps are the central control's step actions.
var controlSteps = map[string]bool{StepTeam: true, StepDelegate: true, StepGoal: true, StepAccept: true, StepMerge: true}

// TeamPlan is a team the Secretary proposes: where, how it is made, who
// is on it (each with its program and model), and the task.
type TeamPlan struct {
	Project     string            `json:"project"`
	ProjectName string            `json:"project_name,omitempty"`
	Dir         string            `json:"dir"`
	Title       string            `json:"title,omitempty"`
	Template    string            `json:"template"`
	Lead        team.MemberSpec   `json:"lead"`
	Workers     []team.MemberSpec `json:"workers,omitempty"`
	Task        string            `json:"task"`
}

// memberIn is a member as the tools take it.
type memberIn struct {
	Program string `json:"program"`
	Model   string `json:"model"`
	Name    string `json:"name"`
	Role    string `json:"role"`
}

// controlArgs are the control tools' own arguments (also a batch step's).
type controlArgs struct {
	Project  string     `json:"project"`
	Title    string     `json:"title_of_team"`
	Template string     `json:"template"`
	Lead     *memberIn  `json:"lead"`
	Members  []memberIn `json:"members"`
	Task     string     `json:"task"`
	Check    string     `json:"check"`
	Clear    bool       `json:"clear"`
	Report   string     `json:"report"`
	Sessions []string   `json:"sessions"`
	Into     string     `json:"into"`
}

// controlStep checks a control step and keeps what it acts on.
func (svc *Svc) controlStep(self string, st WorkStep, in workStepInput) (WorkStep, error) {
	a := in.controlArgs
	switch st.Action {
	case StepTeam:
		tp, err := svc.teamPlan(a, team.FirstNonEmpty(strings.TrimSpace(a.Task), st.Text))
		if err != nil {
			return st, err
		}
		st.Team, st.Text = &tp, ""
	case StepDelegate, StepGoal:
		x, err := svc.secTarget(self, in.Session)
		if err != nil {
			return st, err
		}
		if agentd.GrantsFor(x.Role).IsBot() {
			return st, fmt.Errorf("%s is a Bot: it takes no work", nameOr(x))
		}
		st.Session, st.Target = x.ID, team.FirstNonEmpty(x.Name, x.Title, x.ID)
		st.Text = team.FirstNonEmpty(strings.TrimSpace(a.Task), st.Text)
		if st.Action == StepGoal {
			st.Check, st.Clear = strings.TrimSpace(a.Check), a.Clear
			if !st.Clear && st.Text == "" {
				return st, errors.New("say the goal (text), or clear it (clear: true)")
			}
		} else if st.Text == "" || len(st.Text) > 8000 {
			return st, errors.New("a task of 1 to 8000 bytes is needed")
		}
	case StepAccept:
		d, x, err := svc.h.ReportTask(strings.TrimSpace(a.Report))
		if err != nil {
			return st, fmt.Errorf("%v (see list_reports)", err)
		}
		if d.Status != "done" {
			return st, fmt.Errorf("report %s is %s: only a done report is accepted", team.TaskRef(d.ID), team.FirstNonEmpty(d.Status, "not in"))
		}
		st.Report, st.Session, st.Target = team.TaskRef(d.ID), x.ID, team.FirstNonEmpty(x.Name, x.Title, x.ID)
	case StepMerge:
		if len(a.Sessions) == 0 || len(a.Sessions) > 8 {
			return st, errors.New("give 1 to 8 agents whose work is merged (sessions)")
		}
		for _, s := range a.Sessions {
			x, err := svc.secTarget(self, s)
			if err != nil {
				return st, err
			}
			if !slices.Contains(st.Sessions, x.ID) {
				st.Sessions = append(st.Sessions, x.ID)
				st.Names = append(st.Names, team.FirstNonEmpty(x.Name, x.Title, x.ID))
			}
		}
		if strings.TrimSpace(in.Session) != "" {
			x, err := svc.secTarget(self, in.Session)
			if err != nil {
				return st, fmt.Errorf("into: %v", err)
			}
			st.Session, st.Target = x.ID, team.FirstNonEmpty(x.Name, x.Title, x.ID)
		}
	}
	st.Print = svc.controlPrint(st)
	return st, nil
}

// teamPlan checks a proposed team: a project with a checkout here, a
// template, programs that are installed, a task.
func (svc *Svc) teamPlan(a controlArgs, task string) (TeamPlan, error) {
	tp := TeamPlan{Template: strings.TrimSpace(a.Template), Task: team.Clip(task, 8000), Title: team.Clip(strings.TrimSpace(a.Title), 120)}
	if tp.Task == "" {
		return tp, errors.New("say the team's task (task)")
	}
	pid, err := svc.resolveProject(a.Project)
	if err != nil || pid == "" {
		return tp, fmt.Errorf("say the project (an id or name from overview): %v", err)
	}
	p, err := svc.h.Store().Project(pid)
	if err != nil || p.Repo == "" {
		return tp, fmt.Errorf("project %s has no checkout on this Hub", pid)
	}
	tp.Project, tp.ProjectName, tp.Dir = p.ID, p.Name, p.Repo
	installed := map[string]bool{}
	for _, ag := range svc.h.Manager().Agents() {
		if ag.Installed {
			installed[ag.ID] = true
		}
	}
	member := func(m memberIn) (team.MemberSpec, error) {
		prog := strings.TrimSpace(m.Program)
		if !installed[prog] {
			return team.MemberSpec{}, fmt.Errorf("program %q is not installed here (see models)", prog)
		}
		return team.MemberSpec{Agent: prog, Model: strings.TrimSpace(m.Model), Name: team.NormName(m.Name), Role: strings.TrimSpace(m.Role)}, nil
	}
	ms := a.Members
	if a.Lead != nil {
		ms = append([]memberIn{*a.Lead}, ms...)
	}
	if len(ms) == 0 {
		return tp, errors.New("say who is on it: lead (program and model), and members for a team of several")
	}
	if len(ms) > 8 {
		return tp, errors.New("at most 8 members: start small, the team grows as it works")
	}
	for i, m := range ms {
		spec, err := member(m)
		if err != nil {
			return tp, err
		}
		if i == 0 {
			tp.Lead = spec
		} else {
			tp.Workers = append(tp.Workers, spec)
		}
	}
	switch tp.Template {
	case "":
		tp.Template = team.TemplateSingle
		if len(tp.Workers) > 0 {
			tp.Template = team.TemplateLead
		}
	case team.TemplateSingle, team.TemplateLead, team.TemplateAdvised:
	case team.TemplateVersions:
		if len(tp.Workers) < 2 {
			return tp, errors.New("versions needs at least two members after the lead")
		}
	default:
		return tp, fmt.Errorf("template is single, lead_workers, versions or executor_advisor, not %q", tp.Template)
	}
	return tp, nil
}

// controlPrint is what a control step acts on, as it is now: an agent's
// state, its goal, a report's, the project's checkout. A confirm of a
// step whose print changed does nothing.
func (svc *Svc) controlPrint(st WorkStep) string {
	var parts []string
	switch st.Action {
	case StepTeam:
		top, err := worktree.Root(st.Team.Dir)
		parts = append(parts, top, fmt.Sprint(err == nil))
	case StepDelegate:
		parts = append(parts, svc.sessionPrint(st.Session))
	case StepGoal:
		parts = append(parts, svc.sessionPrint(st.Session))
		if meta, err := svc.h.Manager().Session(st.Session); err == nil && meta.Goal != nil {
			parts = append(parts, meta.Goal.Objective, meta.Goal.State)
		}
	case StepAccept:
		if d, _, err := svc.h.ReportTask(st.Report); err == nil {
			r := svc.h.ReportViews([]store.Delegation{d})[0]
			parts = append(parts, d.Status, d.Reported.String(), r.State)
		} else {
			parts = append(parts, "gone")
		}
	case StepMerge:
		for _, s := range append([]string{st.Session}, st.Sessions...) {
			if s != "" {
				parts = append(parts, svc.sessionPrint(s))
			}
		}
	}
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:8])
}

// checkControl: the step's agents, report or project are as when
// proposed.
func (svc *Svc) checkControl(st WorkStep) error {
	for _, s := range append([]string{st.Session}, st.Sessions...) {
		if s == "" {
			continue
		}
		if x, err := svc.h.Store().Conversation(s); err != nil || !x.DeletedAt.IsZero() {
			return fmt.Errorf("%w: %s is gone", ErrWorkStale, team.FirstNonEmpty(st.Target, s))
		}
	}
	if svc.controlPrint(st) != st.Print {
		return fmt.Errorf("%w: %s moved on", ErrWorkStale, stepWho(st))
	}
	return nil
}

// applyControl does a confirmed control step; what it started or gave
// work to goes on the proposal's goal.
func (svc *Svc) applyControl(ctx context.Context, st WorkStep) (GoalWork, error) {
	h := svc.h
	switch st.Action {
	case StepTeam:
		tp := st.Team
		ts, err := h.CreateTeam(ctx, team.CreateTeamRequest{Title: tp.Title, Description: tp.Task, Dir: tp.Dir, Template: tp.Template,
			Lead: tp.Lead, Workers: tp.Workers, Lang: svc.secRecord().Lang})
		if err != nil {
			return GoalWork{}, err
		}
		name := ts.Name
		if x, err := h.Store().Session(ts.Lead); err == nil {
			name = team.FirstNonEmpty(x.Name, name)
		}
		return GoalWork{Team: ts.ID, Session: ts.Lead, Name: name}, nil
	case StepDelegate:
		if err := h.PrepareDelegation(ctx, st.Session); err != nil {
			return GoalWork{}, err
		}
		x, err := h.Store().Session(st.Session)
		if err != nil {
			return GoalWork{}, err
		}
		// The person's yes: the task is theirs, and so is the report.
		ref := h.GiveTask(store.ToHuman, x, st.Text)
		if _, err := h.Send(store.BusMessage{Team: x.Team, From: store.ToHuman, To: x.ID, Kind: "task",
			Text: strings.TrimRight(st.Text, "\n") + "\n\n" + team.ReportNote(ref)}, []string{x.ID}); err != nil {
			return GoalWork{}, err
		}
		return GoalWork{Session: x.ID, Team: x.Team, Name: st.Target, TaskID: ref}, nil
	case StepGoal:
		req := agentd.GoalRequest{Action: "set", Objective: st.Text, Check: st.Check}
		if st.Clear {
			req = agentd.GoalRequest{Action: "stop"}
		}
		if err := h.Manager().Goal(ctx, st.Session, req); err != nil {
			return GoalWork{}, err
		}
		x, _ := h.Store().Session(st.Session)
		return GoalWork{Session: st.Session, Team: x.Team, Name: st.Target}, nil
	case StepAccept:
		if err := h.AcceptReport(st.Report); err != nil {
			return GoalWork{}, err
		}
		x, _ := h.Store().Session(st.Session)
		return GoalWork{Session: st.Session, Team: x.Team, Name: st.Target, TaskID: st.Report}, nil
	case StepMerge:
		res, err := h.Merge(ctx, team.MergeRequest{Sessions: st.Sessions, Into: st.Session})
		if err != nil {
			return GoalWork{}, err
		}
		x, _ := h.Store().Session(res.Session)
		return GoalWork{Session: res.Session, Team: x.Team, Name: team.FirstNonEmpty(x.Name, st.Target, res.Session)}, nil
	}
	return GoalWork{}, fmt.Errorf("unknown step %q", st.Action)
}

// stepWho names what a control step acts on.
func stepWho(st WorkStep) string {
	switch st.Action {
	case StepTeam:
		if st.Team != nil {
			return team.FirstNonEmpty(st.Team.Title, st.Team.ProjectName, st.Team.Project)
		}
	case StepAccept:
		return st.Report + " of " + st.Target
	case StepMerge:
		s := strings.Join(st.Names, ", ")
		if st.Target != "" {
			s += " into " + st.Target
		}
		return s
	}
	return team.FirstNonEmpty(st.Target, st.Session)
}

// ---- standing grants ----

// Grant kinds (StandingGrant.Kind): GrantStart covers team and delegate
// steps (counted in agents started or given work); the others are their
// step's own name.
const GrantStart = "start"

// grantKinds are the kinds a person may grant, in Settings' order.
var grantKinds = []string{GrantStart, StepGoal, StepAccept, StepRetry, StepReview, StepMerge}

// GrantScopeReviewers limits an accept grant to reviewers' reports.
const GrantScopeReviewers = "reviewers"

// StandingGrant lets the Secretary carry out one kind of its proposals
// itself, at most PerDay in 24 hours (Settings › 秘书; none by default).
type StandingGrant struct {
	Kind   string `json:"kind"`
	PerDay int    `json:"per_day"`
	// Scope narrows it: GrantScopeReviewers for accept.
	Scope string `json:"scope,omitempty"`
}

// GrantedAction is one proposal a standing grant carried out.
type GrantedAction struct {
	At       time.Time `json:"at"`
	Proposal string    `json:"proposal"`
	Kinds    []string  `json:"kinds"`
	Units    int       `json:"units"`
	What     string    `json:"what"`
	Outcome  string    `json:"outcome"`
}

const grantedKey = "secretary/granted"

// grantKindOf is the grant that covers a step ("" none can).
func grantKindOf(action string) string {
	switch action {
	case StepTeam, StepDelegate:
		return GrantStart
	case StepGoal, StepAccept, StepRetry, StepReview, StepMerge:
		return action
	}
	return ""
}

// stepUnits is what a step counts against its grant's allowance: the
// agents a team starts, else one.
func stepUnits(st WorkStep) int {
	if st.Action == StepTeam && st.Team != nil {
		return 1 + len(st.Team.Workers)
	}
	return 1
}

// cleanGrants keeps the known kinds, once each, with an allowance of 1
// to 50.
func cleanGrants(in []StandingGrant) []StandingGrant {
	var out []StandingGrant
	for _, g := range in {
		if !slices.Contains(grantKinds, g.Kind) || g.PerDay <= 0 || slices.ContainsFunc(out, func(x StandingGrant) bool { return x.Kind == g.Kind }) {
			continue
		}
		g.PerDay = min(g.PerDay, 50)
		if g.Kind != StepAccept || g.Scope != GrantScopeReviewers {
			g.Scope = ""
		}
		out = append(out, g)
	}
	return out
}

func (svc *Svc) granted() []GrantedAction {
	var out []GrantedAction
	if v, err := svc.h.Store().GetKV(grantedKey); err == nil {
		_ = json.Unmarshal([]byte(v), &out)
	}
	return out
}

// grantedSince are the runs since t, newest first.
func (svc *Svc) grantedSince(t time.Time) []GrantedAction {
	var out []GrantedAction
	for _, g := range svc.granted() {
		if g.At.After(t) {
			out = append(out, g)
		}
	}
	slices.Reverse(out)
	return out
}

// usedToday is how much of each grant's allowance the last 24 hours
// used.
func (svc *Svc) usedToday(now time.Time) map[string]int {
	used := map[string]int{}
	for _, g := range svc.granted() {
		if now.Sub(g.At) < 24*time.Hour {
			for _, k := range g.Kinds {
				used[k] += g.Units
			}
		}
	}
	return used
}

// noteGranted logs a run (kept 7 days, at most 200).
func (svc *Svc) noteGranted(p WorkProposal, outcome string) {
	a := GrantedAction{At: time.Now().UTC(), Proposal: p.ID, What: workTitle(p), Outcome: outcome}
	for _, st := range p.Steps {
		if k := grantKindOf(st.Action); !slices.Contains(a.Kinds, k) {
			a.Kinds = append(a.Kinds, k)
		}
		a.Units += stepUnits(st)
	}
	svc.grmu.Lock()
	defer svc.grmu.Unlock()
	list := slices.DeleteFunc(svc.granted(), func(g GrantedAction) bool { return time.Since(g.At) > 7*24*time.Hour })
	list = append(list, a)
	if len(list) > 200 {
		list = list[len(list)-200:]
	}
	b, _ := json.Marshal(list)
	_ = svc.h.Store().PutKV(grantedKey, string(b))
}

// grantCovers says whether the person's standing grants cover every step
// of p now, and if not, why ("" when no grant is about it at all).
func (svc *Svc) grantCovers(p WorkProposal, now time.Time) (bool, string) {
	grants := map[string]StandingGrant{}
	for _, g := range svc.secRecord().Grants {
		grants[g.Kind] = g
	}
	if len(grants) == 0 {
		return false, ""
	}
	need := map[string]int{}
	for _, st := range p.Steps {
		k := grantKindOf(st.Action)
		g, ok := grants[k]
		if !ok {
			return false, ""
		}
		if k == StepAccept && g.Scope == GrantScopeReviewers {
			if x, err := svc.h.Store().Session(st.Session); err != nil || x.Origin != "review" {
				return false, "your grant to accept covers only reviewers' reports"
			}
		}
		need[k] += stepUnits(st)
	}
	used := svc.usedToday(now)
	for k, n := range need {
		if used[k]+n > grants[k].PerDay {
			return false, fmt.Sprintf("today's allowance for %s is used (%d of %d)", k, used[k], grants[k].PerDay)
		}
	}
	return true, ""
}

// runGranted carries out a proposal the person's standing grants cover:
// it answers its queue item as the grant (agentd.ByGrant), through
// AnswerPolicy and the same checks as the person's confirm. It returns
// what the Secretary is told ("" for nothing: the proposal waits for the
// person).
func (svc *Svc) runGranted(p WorkProposal) string {
	ok, why := svc.grantCovers(p, time.Now())
	if !ok {
		if why != "" {
			return "proposed (" + p.ID + "): it waits for the person's 确认, as " + why
		}
		return ""
	}
	item := QueuedProposal{ID: p.ID, Type: ProposalWork}.ItemID()
	err := svc.h.Manager().AnswerAs(svc.h.Context(), item, "", agentd.AnswerRequest{By: agentd.ByGrant, Decision: "confirm"})
	if err != nil {
		return fmt.Sprintf("proposed (%s): your standing grant could not carry it out (%v); it waits for the person's 确认", p.ID, err)
	}
	outcome := ""
	if l := svc.lastHandled(); l != nil {
		outcome = l.Outcome
	}
	return fmt.Sprintf("done under the person's standing grant (%s): %s. Say it under 已处理.", p.ID, outcome)
}

// ---- read tools: models, accounts, reports ----

var secControlReadTools = map[string]bool{"models": true, "accounts": true, "list_reports": true}

// SecProgram is an agent program as models shows it.
type SecProgram struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	// Vendor is whose models it runs best: its own vendor's (direct, on
	// that vendor's accounts); other models go through the quota pool.
	Vendor       string `json:"vendor,omitempty"`
	DefaultModel string `json:"default_model,omitempty"`
	Direct       bool   `json:"direct_by_default,omitempty"`
}

// programVendor is the vendor of a program's own models.
func programVendor(id string) string {
	switch id {
	case "claude":
		return "anthropic (claude-* models)"
	case "codex":
		return "openai (gpt-* models)"
	case "gemini":
		return "google (gemini-* models)"
	}
	return ""
}

func (svc *Svc) secControlRead(me store.Session, tool string, args json.RawMessage) (mcpbus.Result, error) {
	var a struct {
		All   bool   `json:"all"`
		Limit int    `json:"limit"`
		Team  string `json:"team"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return mcpbus.Errorf("bad arguments: %v", err), nil
		}
	}
	switch tool {
	case "models":
		var progs []SecProgram
		for _, ag := range svc.h.Manager().Agents() {
			p := SecProgram{ID: ag.ID, Name: ag.Name, Installed: ag.Installed, Vendor: programVendor(ag.ID)}
			if ag.Defaults != nil {
				p.DefaultModel, p.Direct = ag.Defaults.Model, ag.Defaults.Direct
			}
			progs = append(progs, p)
		}
		out := map[string]any{"programs": progs,
			"rule": "Usually run a model on the program of its vendor (claude on Claude Code, gpt on Codex): that goes direct, on the vendor's own accounts. Prefer the vendor whose accounts have quota left now (accounts)."}
		var models struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := svc.gatewayJSON("/v1/models", &models); err == nil {
			by := map[string][]string{}
			for _, m := range models.Data {
				prov, model, ok := strings.Cut(m.ID, "/")
				if ok && prov != "group" {
					by[prov] = append(by[prov], model)
				}
			}
			out["pool_models"] = by
		}
		return team.JSONResult(out), nil
	case "accounts":
		out := map[string]any{"direct_usage": svc.h.DirectUsage()}
		var pool any
		if err := svc.gatewayJSON("/paddock/pool/summary", &pool); err == nil {
			out["pool"] = pool
		} else {
			out["pool_error"] = err.Error()
		}
		direct := map[string]any{}
		for _, ag := range svc.h.Manager().Agents() {
			if !ag.Installed || ag.Native == "" {
				continue
			}
			var pick map[string]any
			if err := svc.gatewayJSON("/paddock/direct?"+url.Values{"kind": {ag.Native}, "peek": {"1"}}.Encode(), &pick); err == nil {
				direct[ag.ID] = pick
			}
		}
		out["direct"] = direct
		out["how_to_read"] = "direct: each program's own vendor accounts, in the order a new session takes them (next), with how full each is (used, 0-100; -1 unknown), when it resets and whether it is usable now. pool: the quota pool's providers. Use quota where there is quota: pick the program whose accounts are usable and least used; avoid one that waits for a reset."
		return team.JSONResult(out), nil
	case "list_reports":
		ds, err := svc.h.Store().Delegations(store.DelegationQuery{Team: a.Team, Reported: true, Limit: clampLimit(a.Limit, 30, 100)})
		if err != nil {
			return mcpbus.Result{}, err
		}
		type row struct {
			ID      string   `json:"id"`
			Agent   string   `json:"agent"`
			Session string   `json:"session"`
			Status  string   `json:"status"`
			State   string   `json:"state,omitempty"`
			Lines   []string `json:"lines"`
			Task    string   `json:"task"`
			Project string   `json:"project,omitempty"`
			By      string   `json:"by,omitempty"`
		}
		var out []row
		for _, r := range svc.h.ReportViews(ds) {
			if !a.All && r.State == team.ReportAccepted {
				continue
			}
			out = append(out, row{ID: r.ID, Agent: r.Name, Session: r.Session, Status: r.Status, State: r.State, Lines: r.Lines,
				Task: team.Clip(team.FirstLine(r.Task, 200), 200), Project: r.ProjectName, By: r.ByName})
		}
		return team.JSONResult(map[string]any{"reports": out}), nil
	}
	return mcpbus.Errorf("unknown tool %q", tool), nil
}

// gatewayJSON reads one of the gateway's read-only endpoints into v.
func (svc *Svc) gatewayJSON(path string, v any) error {
	if svc.gateway() == "" {
		return errors.New("this Hub has no quota gateway")
	}
	ctx, cancel := context.WithTimeout(svc.h.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(svc.gateway(), "/")+path, nil)
	if err != nil {
		return err
	}
	client := svc.h.Options().HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the gateway answered HTTP %d", res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(v)
}
