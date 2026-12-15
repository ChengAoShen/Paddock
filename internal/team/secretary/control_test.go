package secretary

import (
	"context"
	"encoding/json"
	"net/http"
	"paddock/internal/team"
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// onlyProposal is the one waiting work proposal.
func onlyProposal(t *testing.T, e *env) WorkProposal {
	t.Helper()
	ps := e.sec.Secretary().WorkProposals
	if len(ps) != 1 {
		t.Fatalf("want one proposal, got %+v", ps)
	}
	return ps[0]
}

// A goal is given only to a Secretary that is on; it is kept, briefed at
// once and first, judged against its deadline, and only the person drops
// it.
func TestSecretaryGoals(t *testing.T) {
	e := newEnv(t)
	if code := e.postCode(t, "/v1/secretary/goals", GoalInput{Title: "ship the login page"}); code != http.StatusConflict {
		t.Fatalf("a goal to a Secretary that is off: %d", code)
	}
	sec := e.enableSecretary(t, SecretarySettings{Brief: true}).Session
	p := e.project(t)
	var g SecretaryGoal
	e.post(t, "/v1/secretary/goals", GoalInput{Title: "ship the login page", Check: "go test ./login", Project: p.Name,
		Deadline: time.Now().Add(time.Hour)}, &g)
	if g.Status != GoalActive || g.By != GoalByPerson || g.Project != p.ID || g.Risk != GoalRiskSoon {
		t.Fatalf("the goal: %+v", g)
	}
	items := e.sec.goalItems(time.Now())
	if len(items) != 2 || !items[0].urgent || !strings.Contains(items[0].line, g.ID) {
		t.Fatalf("goal items: %+v", items)
	}
	text := e.sec.briefText(append(items, briefItem{key: "x", line: "an approval", group: "elsewhere"}))
	gi, ni := strings.Index(text, "Goals you drive"), strings.Index(text, "Needs you")
	if gi < 0 || ni < gi || !strings.Contains(text, "met when: go test ./login") || !strings.Contains(text, "AT RISK") {
		t.Fatalf("goals first: %s", text)
	}

	// From the chat: the Secretary keeps one; it may say done, never drop.
	r := e.call(t, sec, "track_goal", map[string]any{"title": "faster CI", "deadline": "2030-01-02 10:00", "tz": "UTC"})
	if r.IsError || !strings.Contains(r.Content[0].Text, "goal sg_") {
		t.Fatalf("track_goal: %+v", r)
	}
	var mine SecretaryGoal
	for _, x := range e.sec.Goals() {
		if x.Title == "faster CI" {
			mine = x
		}
	}
	if mine.By != GoalBySecretary || mine.Deadline.Format("2006-01-02 15:04") != "2030-01-02 10:00" {
		t.Fatalf("kept from the chat: %+v", mine)
	}
	if r := e.call(t, sec, "track_goal", map[string]any{"id": mine.ID, "status": "dropped"}); !r.IsError {
		t.Fatal("the Secretary dropped a goal")
	}
	if r := e.call(t, sec, "track_goal", map[string]any{"id": mine.ID, "update": "two of three jobs faster"}); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	var patched SecretaryGoal
	req, _ := http.NewRequest("PATCH", e.api.URL+"/v1/secretary/goals/"+mine.ID, strings.NewReader(`{"status":"dropped"}`))
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("drop: %v %v", res, err)
	}
	_ = json.NewDecoder(res.Body).Decode(&patched)
	res.Body.Close()
	if patched.Status != GoalDropped || patched.Update != "two of three jobs faster" {
		t.Fatalf("dropped: %+v", patched)
	}
	if st := e.sec.Secretary(); len(st.Goals) != 2 || st.Goals[0].Status != GoalActive {
		t.Fatalf("the state's goals, active first: %+v", st.Goals)
	}
	// Past its deadline: late.
	e.sec.updateGoals(func(list []SecretaryGoal) ([]SecretaryGoal, error) {
		for i := range list {
			list[i].Deadline = time.Now().Add(-time.Minute)
		}
		return list, nil
	})
	if g, _ := e.sec.goal(g.ID); g.Risk != GoalRiskLate {
		t.Fatalf("past its deadline: %q", g.Risk)
	}
}

// propose_team keeps a card that starts nothing; its confirm starts the
// team on the goal; a goal dropped since makes it stale.
func TestSecretaryProposeTeam(t *testing.T) {
	e := newEnv(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session
	p := e.project(t)
	var g SecretaryGoal
	e.post(t, "/v1/secretary/goals", GoalInput{Title: "a README", Project: p.ID}, &g)

	if r := e.call(t, sec, "propose_team", map[string]any{"project": p.ID, "lead": map[string]string{"program": "nope"}, "task": "x", "reason": "y"}); !r.IsError {
		t.Fatal("a program that is not installed")
	}
	if r := e.call(t, sec, "propose_team", map[string]any{"project": "nowhere", "lead": map[string]string{"program": "fake"}, "task": "x", "reason": "y"}); !r.IsError {
		t.Fatal("a project that is not there")
	}
	r := e.call(t, sec, "propose_team", map[string]any{"project": p.Name, "lead": map[string]string{"program": "fake", "model": "m1"},
		"task": "write a README", "goal": g.ID, "reason": "the goal needs one agent"})
	if r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	wp := onlyProposal(t, e)
	if wp.Kind != StepTeam || wp.Goal != g.ID || wp.Steps[0].Team.Lead.Agent != "fake" || wp.Steps[0].Team.Template != team.TemplateSingle {
		t.Fatalf("the proposal: %+v", wp)
	}
	if ts, _ := e.h.Store().Teams(); len(ts) != 0 {
		t.Fatal("a team started before the confirm")
	}
	// The item in the queue carries it, for every surface.
	found := false
	for _, a := range e.m.Approvals() {
		found = found || a.ID == (QueuedProposal{ID: wp.ID, Type: ProposalWork}).ItemID() && strings.Contains(string(a.Proposal), `"team"`)
	}
	if !found {
		t.Fatal("not in the queue")
	}
	if err := e.m.AnswerWith(context.Background(), (QueuedProposal{ID: wp.ID, Type: ProposalWork}).ItemID(), agentd.AnswerRequest{Decision: "confirm"}); err != nil {
		t.Fatal(err)
	}
	ts, _ := e.h.Store().Teams()
	if len(ts) != 1 {
		t.Fatalf("teams after the confirm: %d", len(ts))
	}
	got, _ := e.sec.goal(g.ID)
	if len(got.Work) != 1 || got.Work[0].Team != ts[0].ID || got.Work[0].Session != ts[0].Lead {
		t.Fatalf("the goal's work: %+v", got.Work)
	}

	// A goal no longer active: its proposals are stale.
	e.call(t, sec, "propose_team", map[string]any{"project": p.ID, "lead": map[string]string{"program": "fake"}, "task": "more", "goal": g.ID, "reason": "y"})
	wp = onlyProposal(t, e)
	e.sec.PatchGoal(g.ID, GoalPatch{Status: GoalDropped})
	if _, err := e.sec.DecideWorkProposal(context.Background(), wp.ID, true); err == nil || !strings.Contains(err.Error(), "goal") {
		t.Fatalf("a proposal for a dropped goal: %v", err)
	}
}

// propose_delegate gives the task as the person's (its report comes to
// them); propose_goal sets the agent's own goal; propose_accept takes only
// a done report; propose_merge checks what it merges.
func TestSecretaryProposeDelegateGoalAcceptMerge(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session
	ctx := context.Background()

	if r := e.call(t, sec, "propose_delegate", map[string]any{"session": w.ID, "reason": "y"}); !r.IsError {
		t.Fatal("a delegate with no task")
	}
	e.call(t, sec, "propose_delegate", map[string]any{"session": w.ID, "task": "add the tests", "reason": "it knows the code"})
	wp := onlyProposal(t, e)
	before, _ := e.m.Session(w.ID)
	if _, err := e.sec.DecideWorkProposal(ctx, wp.ID, true); err != nil {
		t.Fatal(err)
	}
	ds, _ := e.h.Store().Delegations(store.DelegationQuery{Session: w.ID})
	if len(ds) != 1 || ds[0].By != store.ToHuman || ds[0].Task != "add the tests" {
		t.Fatalf("the task: %+v", ds)
	}
	waitFor(t, "the task delivered", 10*time.Second, func() bool {
		msgs, _ := e.h.Store().Messages(w.ID)
		for _, m := range msgs {
			if strings.Contains(m.Text(), "add the tests") {
				return true
			}
		}
		in, _ := e.h.Store().Inbox(w.ID, false)
		return len(in) > 0
	})

	// idle again after the task's turn (not before it began: a turn
	// between the proposal and its confirm makes it stale, as it should)
	waitFor(t, "idle again", 20*time.Second, func() bool {
		m, _ := e.m.Session(w.ID)
		return m.Status == agentd.StatusIdle && m.Turns > before.Turns
	})
	e.call(t, sec, "propose_goal", map[string]any{"session": w.ID, "text": "all tests pass", "reason": "keep it going"})
	wp = onlyProposal(t, e)
	if wp.Steps[0].Action != StepGoal || wp.Steps[0].Text != "all tests pass" {
		t.Fatalf("goal step: %+v", wp.Steps[0])
	}
	if _, err := e.sec.DecideWorkProposal(ctx, wp.ID, true); err != nil {
		t.Fatal(err)
	}
	if m, _ := e.m.Session(w.ID); m.Goal == nil || !strings.Contains(m.Goal.Objective, "all tests pass") {
		t.Fatalf("the agent's goal: %+v", m.Goal)
	}
	_ = e.m.Goal(ctx, w.ID, agentd.GoalRequest{Action: "stop"})

	// Accept: only a done report, and stale once the person took it.
	d, _ := e.h.Store().CreateDelegation(store.Delegation{Session: w.ID, By: store.ToHuman, Task: "docs"})
	if r := e.call(t, sec, "propose_accept", map[string]any{"report": team.TaskRef(d.ID), "reason": "y"}); !r.IsError {
		t.Fatal("accepted a report not done")
	}
	e.h.Store().UpdateDelegation(d.ID, func(x *store.Delegation) { x.Status, x.Summary, x.Reported = "done", "docs written", time.Now() })
	e.call(t, sec, "propose_accept", map[string]any{"report": team.TaskRef(d.ID), "reason": "meets the check"})
	wp = onlyProposal(t, e)
	if _, err := e.sec.DecideWorkProposal(ctx, wp.ID, true); err != nil {
		t.Fatal(err)
	}
	if r := e.h.ReportViews([]store.Delegation{d})[0]; r.State != team.ReportAccepted {
		t.Fatalf("the report: %q", r.State)
	}

	if r := e.call(t, sec, "propose_merge", map[string]any{"sessions": []string{}, "reason": "y"}); !r.IsError {
		t.Fatal("a merge of nothing")
	}
	e.call(t, sec, "propose_merge", map[string]any{"sessions": []string{w.ID}, "reason": "one branch"})
	wp = onlyProposal(t, e)
	if wp.Steps[0].Names[0] == "" || wp.Steps[0].Print == "" {
		t.Fatalf("merge step: %+v", wp.Steps[0])
	}
	// The agent moves on: stale.
	e.h.Store().UpdateSession(w.ID, func(x *store.Session) { x.ReportStatus, x.ReportSummary = "failed", "x" })
	if _, err := e.sec.DecideWorkProposal(ctx, wp.ID, true); err == nil {
		t.Fatal("a stale merge went through")
	}
}

// Standing grants: none by default; one covers its kind up to its daily
// allowance, through the queue (logged, the 已处理 lines); past it, or
// out of its scope, the proposal waits; unknown kinds are not kept.
func TestSecretaryStandingGrants(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	st := e.enableSecretary(t, SecretarySettings{Grants: []StandingGrant{{Kind: GrantStart, PerDay: 1}, {Kind: "approval", PerDay: 9},
		{Kind: StepAccept, PerDay: 5, Scope: GrantScopeReviewers}}})
	sec := st.Session
	if len(st.Grants) != 2 {
		t.Fatalf("kept grants: %+v", st.Grants)
	}
	r := e.call(t, sec, "propose_delegate", map[string]any{"session": w.ID, "task": "lint it", "reason": "small"})
	if r.IsError || !strings.Contains(r.Content[0].Text, "standing grant") {
		t.Fatalf("under the grant: %+v", r)
	}
	s := e.sec.Secretary()
	if len(s.WorkProposals) != 0 || len(s.Granted) != 1 || s.GrantsUsed[GrantStart] != 1 || !strings.Contains(s.LastHandled.Outcome, "standing grant") {
		t.Fatalf("after the grant ran: %+v %+v %+v", s.WorkProposals, s.Granted, s.LastHandled)
	}
	if ds, _ := e.h.Store().Delegations(store.DelegationQuery{Session: w.ID}); len(ds) != 1 {
		t.Fatalf("the task given: %+v", ds)
	}
	// Past the allowance: it waits for the person.
	r = e.call(t, sec, "propose_delegate", map[string]any{"session": w.ID, "task": "and format it", "reason": "small"})
	if r.IsError || !strings.Contains(r.Content[0].Text, "allowance") {
		t.Fatalf("past the allowance: %+v", r)
	}
	onlyProposal(t, e)
	e.sec.DecideWorkProposal(context.Background(), onlyProposal(t, e).ID, false)

	// accept only for reviewers: an ordinary agent's report waits.
	d, _ := e.h.Store().CreateDelegation(store.Delegation{Session: w.ID, By: store.ToHuman, Task: "docs"})
	e.h.Store().UpdateDelegation(d.ID, func(x *store.Delegation) { x.Status, x.Reported = "done", time.Now() })
	r = e.call(t, sec, "propose_accept", map[string]any{"report": team.TaskRef(d.ID), "reason": "ok"})
	if !strings.Contains(r.Content[0].Text, "reviewers") {
		t.Fatalf("out of the grant's scope: %+v", r)
	}
	onlyProposal(t, e)
	// A reviewer's report: the grant takes it.
	e.h.Store().UpdateSession(w.ID, func(x *store.Session) { x.Origin = "review" })
	e.sec.DecideWorkProposal(context.Background(), onlyProposal(t, e).ID, false)
	r = e.call(t, sec, "propose_accept", map[string]any{"report": team.TaskRef(d.ID), "reason": "ok"})
	if !strings.Contains(r.Content[0].Text, "standing grant") {
		t.Fatalf("a reviewer's report under the grant: %+v", r)
	}
	// A retry has no grant: it waits, and says nothing of grants.
	e.call(t, sec, "session_summary", map[string]string{"session": w.ID})
	r = e.call(t, sec, "propose_retry", map[string]any{"session": w.ID, "reason": "quota"})
	if strings.Contains(r.Content[0].Text, "grant") {
		t.Fatalf("a retry with no grant: %+v", r)
	}
}

// The read tools the Secretary chooses with.
func TestSecretaryControlReads(t *testing.T) {
	e := newEnv(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session
	r := e.call(t, sec, "models", map[string]any{})
	if r.IsError || !strings.Contains(r.Content[0].Text, `"fake"`) || !strings.Contains(r.Content[0].Text, "vendor") {
		t.Fatalf("models: %+v", r)
	}
	if r := e.call(t, sec, "accounts", map[string]any{}); r.IsError || !strings.Contains(r.Content[0].Text, "direct_usage") {
		t.Fatalf("accounts: %+v", r)
	}
	if r := e.call(t, sec, "list_reports", map[string]any{}); r.IsError || !strings.Contains(r.Content[0].Text, "reports") {
		t.Fatalf("list_reports: %+v", r)
	}
}
