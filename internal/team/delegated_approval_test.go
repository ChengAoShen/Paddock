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

func TestApprovalDelegateRouting(t *testing.T) {
	e := newEnv(t)
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Routing", Dir: t.TempDir(), Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: "edit"}}, &team)
	lead, err := e.h.db.Session(team.Lead)
	if err != nil {
		t.Fatal(err)
	}
	nested, _, err := e.h.spawnWorker(context.Background(), lead, team.ID, MemberSpec{Agent: "fake"}, workerName{By: lead.ID, Name: "Nested"}, "worker", "", "delegate")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.h.db.PutSession(store.Session{ID: "member", Team: team.ID, Kind: store.KindAgent, DelegatedBy: nested.ID}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, tc := range []struct {
		name     string
		approval agentd.Approval
		want     string
	}{
		{"routine", agentd.Approval{Type: agentd.ApprovalPermission, Created: now}, nested.ID},
		{"timeout", agentd.Approval{Type: agentd.ApprovalPermission, Created: now.Add(-delegatedApprovalWait)}, ""},
		{"danger", agentd.Approval{Type: agentd.ApprovalPermission, Created: now, Danger: []agentd.GuardHit{{}}}, ""},
		{"inside ceiling", agentd.Approval{Type: agentd.ApprovalMode, Created: now, Mode: &agentd.ModeRequest{Mode: "edit"}}, nested.ID},
		{"above ceiling", agentd.Approval{Type: agentd.ApprovalMode, Created: now, Mode: &agentd.ModeRequest{Mode: "bypass"}}, ""},
		{"question", agentd.Approval{Type: agentd.ApprovalQuestion, Created: now}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.approval.Session = "member"
			if got := e.h.ApprovalDelegate(tc.approval); got != tc.want {
				t.Fatalf("recipient = %q, want %q", got, tc.want)
			}
		})
	}
	if _, err := e.m.SetMode(context.Background(), nested.ID, agentd.ModeSetRequest{Mode: "ask"}); err != nil {
		t.Fatal(err)
	}
	higherMode := agentd.Approval{Session: "member", Type: agentd.ApprovalMode, Created: now, Mode: &agentd.ModeRequest{Mode: "edit"}}
	// Above what its delegator may give: one level up, to the lead (edit).
	if got := e.h.ApprovalDelegate(higherMode); got != lead.ID {
		t.Fatalf("mode above delegator's current mode routed to %q, want the lead", got)
	}
	if _, err := e.m.SetMode(context.Background(), nested.ID, agentd.ModeSetRequest{Mode: "edit"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.h.db.UpdateSession("member", func(row *store.Session) { row.Role = "researcher" }); err != nil {
		t.Fatal(err)
	}
	mode := agentd.Approval{Session: "member", Type: agentd.ApprovalMode, Created: now, Mode: &agentd.ModeRequest{Mode: "edit"}}
	if got := e.h.ApprovalDelegate(mode); got != "" {
		t.Fatalf("read-only role routed to %q", got)
	}
	if err := e.m.Stop(context.Background(), nested.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.h.ApprovalDelegate(agentd.Approval{Session: "member", Type: agentd.ApprovalPermission, Created: now}); got != lead.ID {
		t.Fatalf("stopped delegator: approval routed to %q, want the lead", got)
	}
	if err := e.m.Stop(context.Background(), lead.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.h.ApprovalDelegate(agentd.Approval{Session: "member", Type: agentd.ApprovalPermission, Created: now}); got != "" {
		t.Fatalf("nobody up the chain: routed to %q, want the person", got)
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
	result, err := e.h.answerDelegatedApproval(ctx, worker.ID, pending.ID, "allow", "")
	if err != nil || !result.IsError {
		t.Fatalf("worker answered its own approval: %+v, %v", result, err)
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
	for _, ev := range e.h.readLog(worker.ID) {
		if ev.Kind == agentd.EventResolved && strings.Contains(string(ev.Data), `"by":"bypass"`) {
			return
		}
	}
	t.Fatal("permission was not automatically resolved in bypass mode")
}
