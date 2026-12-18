package team

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// The approvals audit (docs/audit-0.0.23/approvals.md): each case of
// docs/权限与通讯.md §3–6 driven through the real code paths with fake
// agents, checking who answers it and whether it counts for the person.

// auditTeam is a lead in leadMode and a teammate in workerMode it
// delegated to.
func auditTeam(t *testing.T, e *env, leadMode, workerMode string) (lead, worker store.Session) {
	t.Helper()
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Audit", Dir: t.TempDir(), Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: leadMode}}, &team)
	lead, err := e.h.db.Session(team.Lead)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "lead idle", 30*time.Second, func() bool { m, err := e.m.Session(lead.ID); return err == nil && m.Status == agentd.StatusIdle })
	worker, _, err = e.h.spawnWorker(context.Background(), lead, team.ID, MemberSpec{Agent: "fake", Mode: workerMode},
		workerName{By: lead.ID, Name: "Worker"}, "worker", "", "delegate")
	if err != nil {
		t.Fatal(err)
	}
	return lead, worker
}

// ask has session run script and returns the item it waits on.
func (e *env) ask(t *testing.T, session string, step acptest.Step) agentd.Approval {
	t.Helper()
	before := map[string]bool{}
	for _, a := range e.m.Approvals() {
		before[a.ID] = true
	}
	if err := e.m.Prompt(context.Background(), session, agentd.PromptRequest{Text: acptest.Script(step)}); err != nil {
		t.Fatal(err)
	}
	var out agentd.Approval
	waitFor(t, "an approval of "+session, 30*time.Second, func() bool {
		for _, a := range e.m.Approvals() {
			if a.Session == session && !before[a.ID] {
				out = a
				return true
			}
		}
		return false
	})
	return out
}

// queued is the item id as the one queue has it now.
func (e *env) queued(t *testing.T, id string) agentd.Approval {
	t.Helper()
	for _, a := range e.m.Queue() {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("approval %s not in the queue", id)
	return agentd.Approval{}
}

// needsYou says whether the item is in the person's Needs-you list.
func (e *env) needsYou(id string) bool {
	for _, it := range e.h.Attention() {
		if it.ApprovalID == id {
			return it.NeedsYou
		}
	}
	return false
}

// approvalMessages are the bus messages that told lead about item id.
func (e *env) approvalMessages(t *testing.T, lead, id string) int {
	t.Helper()
	msgs, err := e.h.db.Inbox(lead, false)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range msgs {
		if m.Kind == "approval" && strings.Contains(m.Text, id) {
			n++
		}
	}
	return n
}

func bash(cmd string) acptest.Step {
	return acptest.Step{Perm: &acptest.Perm{Title: cmd, Kind: "execute", Tool: "Bash", Input: args(map[string]string{"command": cmd})}}
}

func TestAuditTeammateApprovals(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	lead, worker := auditTeam(t, e, "edit", "ask")

	// A plain request: the lead's, not the person's; the lead is told.
	plain := e.ask(t, worker.ID, bash("make test"))
	if q := e.queued(t, plain.ID); q.Assignee != agentd.AssigneeAgent || q.AssigneeID != lead.ID {
		t.Fatalf("teammate request: %+v", q)
	}
	if e.needsYou(plain.ID) {
		t.Fatal("a request the lead handles counts as needing the person")
	}
	waitFor(t, "the lead told", 10*time.Second, func() bool { return e.approvalMessages(t, lead.ID, plain.ID) == 1 })
	if r, _ := e.h.answerDelegatedApproval(ctx, lead.ID, plain.ID, "always", ""); !r.IsError {
		t.Fatal("the lead made a rule")
	}
	if r, _ := e.h.answerDelegatedApproval(ctx, lead.ID, plain.ID, "allow", ""); r.IsError {
		t.Fatalf("lead allow: %+v", r)
	}
	e.idle(t, worker.ID, 1)

	// Dangerous: the person's.
	danger := e.ask(t, worker.ID, bash("git push --force origin main"))
	if len(danger.Danger) == 0 {
		t.Fatalf("the guard did not flag the command: %+v", danger)
	}
	if q := e.queued(t, danger.ID); q.Assignee != agentd.AssigneePerson || !e.needsYou(danger.ID) {
		t.Fatalf("dangerous teammate request: %+v", q)
	}
	if err := e.m.AnswerWith(ctx, danger.ID, agentd.AnswerRequest{Decision: "reject"}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, worker.ID, 2)

	// A question: the person's.
	form := json.RawMessage(`{"message":"Which DB?","requestedSchema":{"type":"object","properties":{"db":{"type":"string","title":"DB"}}}}`)
	q := e.ask(t, worker.ID, acptest.Step{Ask: form})
	if x := e.queued(t, q.ID); x.Type != agentd.ApprovalQuestion || x.Assignee != agentd.AssigneePerson || !e.needsYou(q.ID) {
		t.Fatalf("teammate question: %+v", x)
	}
	if err := e.m.AnswerWith(ctx, q.ID, agentd.AnswerRequest{Decision: "decline"}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, worker.ID, 3)

	// A mode above the lead's (edit): the person's; within it: the lead's.
	above := e.ask(t, worker.ID, acptest.Step{Tool: "request_mode", Args: args(map[string]string{"mode": "bypass", "reason": "all"})})
	if x := e.queued(t, above.ID); x.Assignee != agentd.AssigneePerson || !e.needsYou(above.ID) {
		t.Fatalf("mode above the lead's: %+v", x)
	}
	if err := e.m.AnswerWith(ctx, above.ID, agentd.AnswerRequest{Decision: "reject"}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, worker.ID, 4)
	within := e.ask(t, worker.ID, acptest.Step{Tool: "request_mode", Args: args(map[string]string{"mode": "edit", "reason": "edits"})})
	if x := e.queued(t, within.ID); x.Assignee != agentd.AssigneeAgent {
		t.Fatalf("mode within the lead's: %+v", x)
	}
	// Escalated: the person's, marked.
	if r, _ := e.h.answerDelegatedApproval(ctx, lead.ID, within.ID, "escalate", ""); r.IsError {
		t.Fatalf("escalate: %+v", r)
	}
	if x := e.queued(t, within.ID); x.Assignee != agentd.AssigneePerson || !x.Escalated || !e.needsYou(within.ID) {
		t.Fatalf("escalated: %+v", x)
	}
	if err := e.m.AnswerWith(ctx, within.ID, agentd.AnswerRequest{Decision: "reject"}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, worker.ID, 5)

	// The person stopped the lead: its teammate's request is the person's.
	stopped := e.ask(t, worker.ID, bash("make lint"))
	if x := e.queued(t, stopped.ID); x.Assignee != agentd.AssigneeAgent {
		t.Fatalf("before the stop: %+v", x)
	}
	if err := e.m.Stop(ctx, lead.ID); err != nil {
		t.Fatal(err)
	}
	if x := e.queued(t, stopped.ID); x.Assignee != agentd.AssigneePerson || !e.needsYou(stopped.ID) {
		t.Fatalf("lead stopped: %+v", x)
	}
}

// The lead waits on the person: its teammate's request is the person's
// meanwhile; once the lead is free again it is the lead's, and the lead
// is told about it then (it was not when it was asked).
func TestAuditDelegatorWaitingThenFree(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	lead, worker := auditTeam(t, e, "ask", "ask")
	own := e.ask(t, lead.ID, bash("make deploy"))
	item := e.ask(t, worker.ID, bash("make test"))
	if x := e.queued(t, item.ID); x.Assignee != agentd.AssigneePerson {
		t.Fatalf("lead waiting: %+v", x)
	}
	if err := e.m.AnswerWith(ctx, own.ID, agentd.AnswerRequest{Decision: "reject"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the lead free", 10*time.Second, func() bool {
		m, err := e.m.Session(lead.ID)
		return err == nil && m.Status != agentd.StatusWaiting
	})
	if x := e.queued(t, item.ID); x.Assignee != agentd.AssigneeAgent || x.AssigneeID != lead.ID {
		t.Fatalf("lead free again: %+v", x)
	}
	waitFor(t, "the lead told", 10*time.Second, func() bool { return e.approvalMessages(t, lead.ID, item.ID) == 1 })
}

// A delegator that waits on its own delegator (not on the person) still
// answers its teammate's request: only waiting on the person passes it on.
func TestAuditNestedDelegatorWaitingOnAgent(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	lead, middle := auditTeam(t, e, "edit", "ask")
	team := lead.Team
	bottom, _, err := e.h.spawnWorker(ctx, middle, team, MemberSpec{Agent: "fake", Mode: "ask"}, workerName{By: middle.ID, Name: "Bottom"}, "worker", "", "delegate")
	if err != nil {
		t.Fatal(err)
	}
	up := e.ask(t, middle.ID, bash("make test"))
	if x := e.queued(t, up.ID); x.Assignee != agentd.AssigneeAgent || x.AssigneeID != lead.ID {
		t.Fatalf("middle's request: %+v", x)
	}
	item := e.ask(t, bottom.ID, bash("make lint"))
	if x := e.queued(t, item.ID); x.Assignee != agentd.AssigneeAgent || x.AssigneeID != middle.ID {
		t.Fatalf("bottom's request while middle waits on the lead: %+v", x)
	}
}
