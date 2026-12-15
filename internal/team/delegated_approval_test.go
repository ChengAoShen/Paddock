package team

import (
	"context"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// A teammate's request goes to the agent that delegated its work, with
// no timer; the person gets it only when that agent cannot answer it.
func TestApprovalDelegateRouting(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Routing", Dir: t.TempDir(), Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: "edit"}}, &team)
	lead, err := e.h.db.Session(team.Lead)
	if err != nil {
		t.Fatal(err)
	}
	nested, _, err := e.h.spawnWorker(ctx, lead, team.ID, MemberSpec{Agent: "fake"}, workerName{By: lead.ID, Name: "Nested"}, "worker", "", "delegate")
	if err != nil {
		t.Fatal(err)
	}
	if err := putRow(e.h.db, store.Session{ID: "member", Team: team.ID, Kind: store.KindAgent, DelegatedBy: nested.ID}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, tc := range []struct {
		name     string
		approval agentd.Approval
		want     string
	}{
		{"routine", agentd.Approval{Type: agentd.ApprovalPermission, Created: now}, nested.ID},
		{"no timer", agentd.Approval{Type: agentd.ApprovalPermission, Created: now.Add(-time.Hour)}, nested.ID},
		{"danger", agentd.Approval{Type: agentd.ApprovalPermission, Created: now, Danger: []agentd.GuardHit{{}}}, ""},
		{"within its mode", agentd.Approval{Type: agentd.ApprovalMode, Created: now, Mode: &agentd.ModeRequest{Mode: "edit"}}, nested.ID},
		{"above its mode", agentd.Approval{Type: agentd.ApprovalMode, Created: now, Mode: &agentd.ModeRequest{Mode: "bypass"}}, ""},
		{"question", agentd.Approval{Type: agentd.ApprovalQuestion, Created: now}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.approval.Session = "member"
			if got := e.h.approvalDelegator(tc.approval); got != tc.want {
				t.Fatalf("recipient = %q, want %q", got, tc.want)
			}
		})
	}
	if _, err := e.m.SetMode(ctx, nested.ID, agentd.ModeSetRequest{Mode: "ask"}); err != nil {
		t.Fatal(err)
	}
	// Above its delegator's own mode: the person's (never one level up).
	if got := e.h.approvalDelegator(agentd.Approval{Session: "member", Type: agentd.ApprovalMode, Created: now, Mode: &agentd.ModeRequest{Mode: "edit"}}); got != "" {
		t.Fatalf("mode above the delegator's routed to %q, want the person", got)
	}
	// Under the plan switch, its own mode is the one beneath.
	if _, err := e.m.SetMode(ctx, nested.ID, agentd.ModeSetRequest{Mode: "edit"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.SetMode(ctx, nested.ID, agentd.ModeSetRequest{Mode: "plan"}); err != nil {
		t.Fatal(err)
	}
	if got := e.h.approvalDelegator(agentd.Approval{Session: "member", Type: agentd.ApprovalMode, Created: now, Mode: &agentd.ModeRequest{Mode: "edit"}}); got != nested.ID {
		t.Fatalf("delegator in plan over edit: routed to %q", got)
	}
	if _, err := e.h.db.UpdateSession("member", func(row *store.Session) { row.Role = "researcher" }); err != nil {
		t.Fatal(err)
	}
	if got := e.h.approvalDelegator(agentd.Approval{Session: "member", Type: agentd.ApprovalMode, Created: now, Mode: &agentd.ModeRequest{Mode: "edit"}}); got != "" {
		t.Fatalf("read-only role routed to %q", got)
	}
	// The person stopped the delegator: the person's.
	if err := e.m.Stop(ctx, nested.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.h.approvalDelegator(agentd.Approval{Session: "member", Type: agentd.ApprovalPermission, Created: now}); got != "" {
		t.Fatalf("stopped delegator: approval routed to %q, want the person", got)
	}
	// The lead's own requests (the person delegated) are the person's.
	if got := e.h.approvalDelegator(agentd.Approval{Session: lead.ID, Type: agentd.ApprovalPermission, Created: now}); got != "" {
		t.Fatalf("the lead's request routed to %q", got)
	}
}

// A delegator that is only asleep (stopped by the idle sweep) still gets
// its teammate's request: the message wakes it.
func TestApprovalWakesSleepingDelegator(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Asleep", Dir: t.TempDir(), Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: "edit"}}, &team)
	lead, _ := e.h.db.Session(team.Lead)
	waitFor(t, "lead idle", 30*time.Second, func() bool { m, err := e.m.Session(lead.ID); return err == nil && m.Status == agentd.StatusIdle })
	if err := putRow(e.h.db, store.Session{ID: "member", Team: team.ID, Kind: store.KindAgent, DelegatedBy: lead.ID}); err != nil {
		t.Fatal(err)
	}
	if err := e.m.StopIdleSession(ctx, lead.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.h.approvalDelegator(agentd.Approval{Session: "member", Type: agentd.ApprovalPermission, Created: time.Now()}); got != lead.ID {
		t.Fatalf("asleep delegator: routed to %q, want it", got)
	}
}

func TestDelegatedApprovalAnswer(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Routing", Dir: t.TempDir(), Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: "edit"}}, &team)
	lead, err := e.h.db.Session(team.Lead)
	if err != nil {
		t.Fatal(err)
	}
	worker, _, err := e.h.spawnWorker(ctx, lead, team.ID, MemberSpec{Agent: "fake", Mode: "ask"}, workerName{By: lead.ID, Name: "Worker"}, "worker", "", "delegate")
	if err != nil {
		t.Fatal(err)
	}
	script := acptest.Script(acptest.Step{Tool: "request_mode", Args: args(map[string]string{"mode": "edit", "reason": "work in checkout"})})
	if err := e.m.Prompt(ctx, worker.ID, agentd.PromptRequest{Text: script}); err != nil {
		t.Fatal(err)
	}
	var pending agentd.Approval
	waitFor(t, "delegated mode request", 10*time.Second, func() bool {
		for _, a := range e.m.Approvals() {
			if a.Session == worker.ID && a.Type == agentd.ApprovalMode {
				pending = a
				return true
			}
		}
		return false
	})
	if got := e.m.HumanApprovals(); len(got) != 0 {
		t.Fatalf("delegated approval exposed to person: %+v", got)
	}
	// One queue: the item is in it, assigned to the lead.
	var queued agentd.Approval
	for _, a := range e.m.Queue() {
		if a.ID == pending.ID {
			queued = a
		}
	}
	if queued.Assignee != agentd.AssigneeAgent || queued.AssigneeID != lead.ID || queued.AssigneeName == "" {
		t.Fatalf("queue item %+v", queued)
	}
	result, err := e.h.answerDelegatedApproval(ctx, worker.ID, pending.ID, "allow", "")
	if err != nil || !result.IsError {
		t.Fatalf("worker answered its own approval: %+v, %v", result, err)
	}
	// "Allow all" never answers a mode request, even by its id.
	if res, _ := e.m.AnswerBatch(ctx, agentd.BatchRequest{IDs: []string{pending.ID}, AnswerRequest: agentd.AnswerRequest{Decision: "allow"}}); len(res.Answered) != 0 {
		t.Fatalf("batch allowed a mode request: %+v", res)
	}
	result, err = e.h.answerDelegatedApproval(ctx, lead.ID, pending.ID, "allow", "")
	if err != nil || result.IsError {
		t.Fatalf("lead could not answer: %+v, %v", result, err)
	}
	waitFor(t, "worker applies mode grant", 10*time.Second, func() bool {
		meta, _ := e.m.Session(worker.ID)
		return meta.PermissionMode == agentd.ModeEdit
	})
}

func TestDelegatedMemberInheritsBypass(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Bypass", Dir: t.TempDir(), Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: "bypass"}}, &team)
	lead, err := e.h.db.Session(team.Lead)
	if err != nil {
		t.Fatal(err)
	}
	script := acptest.Script(acptest.Step{Perm: &acptest.Perm{Title: "make test", Kind: "execute", Tool: "Bash",
		Input: args(map[string]string{"command": "make test"})}})
	worker, meta, err := e.h.spawnWorker(ctx, lead, team.ID, MemberSpec{Agent: "fake"}, workerName{By: lead.ID, Name: "Worker"}, "worker", script, "delegate")
	if err != nil {
		t.Fatal(err)
	}
	if meta.PermissionMode != agentd.ModeBypass {
		t.Fatalf("worker mode = %q", meta.PermissionMode)
	}
	e.idle(t, worker.ID, 1)
	for _, ev := range e.h.ReadLog(worker.ID) {
		if ev.Kind == agentd.EventResolved && strings.Contains(string(ev.Data), `"by":"bypass"`) {
			return
		}
	}
	t.Fatal("permission was not automatically resolved in bypass mode")
}

// Escalated by its delegator, a teammate's request is the person's: it
// shows in what needs them, marked so.
func TestDelegatedApprovalEscalated(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Escalate", Dir: t.TempDir(), Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: "edit"}}, &team)
	lead, _ := e.h.db.Session(team.Lead)
	worker, _, err := e.h.spawnWorker(ctx, lead, team.ID, MemberSpec{Agent: "fake", Mode: "ask"}, workerName{By: lead.ID, Name: "Worker"}, "worker", "", "delegate")
	if err != nil {
		t.Fatal(err)
	}
	script := acptest.Script(acptest.Step{Tool: "request_mode", Args: args(map[string]string{"mode": "edit", "reason": "edits"})})
	if err := e.m.Prompt(ctx, worker.ID, agentd.PromptRequest{Text: script}); err != nil {
		t.Fatal(err)
	}
	var id string
	waitFor(t, "mode request", 10*time.Second, func() bool {
		for _, a := range e.m.Queue() {
			if a.Session == worker.ID && a.Assignee == agentd.AssigneeAgent {
				id = a.ID
				return true
			}
		}
		return false
	})
	if r, _ := e.h.answerDelegatedApproval(ctx, lead.ID, id, "escalate", ""); r.IsError {
		t.Fatalf("escalate: %+v", r)
	}
	human := e.m.HumanApprovals()
	if len(human) != 1 || human[0].ID != id || !human[0].Escalated {
		t.Fatalf("escalated item not the person's: %+v", human)
	}
	// Answered, its record goes.
	if err := e.m.AnswerWith(ctx, id, agentd.AnswerRequest{Decision: "reject"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "escalation record dropped", 10*time.Second, func() bool { _, err := e.h.db.GetKV(escalatedKey + id); return err != nil })
}

// A bypass lead with the plan switch on gives a new teammate bypass, not
// plan; a teammate started in plan goes back to bypass when it leaves it.
func TestTeammateCopiesModeNotPlan(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Plan", Dir: t.TempDir(), Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: "bypass"}}, &team)
	lead, _ := e.h.db.Session(team.Lead)
	on := true
	if _, err := e.m.SetMode(ctx, lead.ID, agentd.ModeSetRequest{Plan: &on}); err != nil {
		t.Fatal(err)
	}
	_, meta, err := e.h.spawnWorker(ctx, lead, team.ID, MemberSpec{Agent: "fake"}, workerName{By: lead.ID, Name: "W1"}, "worker", "", "delegate")
	if err != nil || meta.PermissionMode != agentd.ModeBypass {
		t.Fatalf("teammate of a bypass lead in plan: %q %v", meta.PermissionMode, err)
	}
	_, meta, err = e.h.spawnWorker(ctx, lead, team.ID, MemberSpec{Agent: "fake", Mode: "plan"}, workerName{By: lead.ID, Name: "W2"}, "worker", "", "delegate")
	if err != nil || meta.PermissionMode != agentd.ModePlan || meta.WorkMode != agentd.ModeBypass {
		t.Fatalf("teammate started in plan: %q over %q %v", meta.PermissionMode, meta.WorkMode, err)
	}
}

// Read-only roles get plan mode and no worktree.
func TestReadOnlyRole(t *testing.T) {
	for _, c := range []struct {
		role, mode, want string
		ro               bool
	}{
		{"advisor", "", agentd.ModePlan, true},
		{"调研", agentd.ModeBypass, agentd.ModePlan, true},
		{"Research", "", agentd.ModePlan, true},
		{"worker", agentd.ModePlan, agentd.ModePlan, true},
		{"worker", agentd.ModeBypass, agentd.ModeBypass, false},
		{"backend", "", "", false},
	} {
		if mode, ro := ReadOnlyMode(c.role, c.mode); mode != c.want || ro != c.ro {
			t.Errorf("%q %q: %q %v", c.role, c.mode, mode, ro)
		}
	}
}
