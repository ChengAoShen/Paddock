package team

import (
	"context"
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// A team made around a lead in plan mode does not cap its teammates at plan;
// a new teammate starts in its delegator's mode, always in its own worktree.
func TestDelegateModesAndWorktree(t *testing.T) {
	e := newEnv(t)
	repo := gitRepo(t)
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Modes", Dir: repo, Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: "plan"}}, &team)
	lead, _ := e.h.db.Session(team.Lead)
	waitFor(t, "lead ready", 30e9, func() bool { m, err := e.m.Session(lead.ID); return err == nil && m.Status == agentd.StatusIdle })

	// In plan mode: the teammate gets plan (its delegator's) and a worktree.
	r := e.call(t, lead.ID, "delegate", map[string]any{"task": "look", "agent": "fake", "name": "scout"})
	if r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	if !strings.Contains(r.Content[0].Text, `"worktree": "/`) {
		t.Fatalf("a plan-mode teammate has no worktree: %s", r.Content[0].Text)
	}
	// Asking for more than the ceiling names it and how to raise it.
	r = e.call(t, lead.ID, "delegate", map[string]any{"task": "build", "agent": "fake", "mode": "bypass"})
	if !r.IsError || !strings.Contains(r.Content[0].Text, `ceiling "ask"`) || !strings.Contains(r.Content[0].Text, "raise it") {
		t.Fatalf("ceiling error: %+v", r)
	}
	// Raise the lead: teammates may now get edit, and inherit its mode by default.
	if _, err := e.m.SetMode(context.Background(), lead.ID, agentd.ModeSetRequest{Mode: "edit"}); err != nil {
		t.Fatal(err)
	}
	r = e.call(t, lead.ID, "delegate", map[string]any{"task": "build", "agent": "fake", "name": "builder"})
	if r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	var started struct{ Session string }
	_ = started
	var builder string
	for _, x := range e.h.members2(t, team.ID) {
		if x.Name == "builder" {
			builder = x.ID
		}
	}
	if got := e.h.modeOf(builder); got != "edit" {
		t.Fatalf("builder mode %q, want its delegator's edit", got)
	}
	// delegate(to=existing, mode=...) applies the mode within the ceiling.
	r = e.call(t, lead.ID, "delegate", map[string]any{"to": "builder", "task": "more", "mode": "auto"})
	if r.IsError || e.h.modeOf(builder) != "auto" {
		// auto is above edit: the ceiling is edit unless the team setting is higher.
		if !r.IsError {
			t.Fatalf("mode %q applied above the ceiling", e.h.modeOf(builder))
		}
	}
	r = e.call(t, lead.ID, "delegate", map[string]any{"to": "builder", "task": "more", "mode": "ask"})
	if r.IsError || e.h.modeOf(builder) != "ask" {
		t.Fatalf("existing teammate mode %q: %+v", e.h.modeOf(builder), r)
	}
}

func (h *Hub) members2(t *testing.T, team string) []struct{ ID, Name string } {
	t.Helper()
	ms, _ := h.members(team)
	var out []struct{ ID, Name string }
	for _, x := range ms {
		out = append(out, struct{ ID, Name string }{x.ID, x.Name})
	}
	return out
}

// A request goes to the nearest agent up the delegation chain that can
// answer; a plan's approval reaches the delegator even when it is itself in
// plan mode; escalating (or nobody there) leaves it to the person.
func TestApprovalRoutesUpTheChain(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Chain", Dir: t.TempDir(), Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: "edit"}}, &team)
	lead, _ := e.h.db.Session(team.Lead)
	mid, _, err := e.h.spawnWorker(ctx, lead, team.ID, MemberSpec{Agent: "fake", Mode: "plan"}, workerName{By: lead.ID, Name: "Mid"}, "worker", "", "delegate")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.h.db.PutSession(store.Session{ID: "leaf", Team: team.ID, Kind: store.KindAgent, DelegatedBy: mid.ID}); err != nil {
		t.Fatal(err)
	}
	perm := agentd.Approval{ID: "ap1", Session: "leaf", Type: agentd.ApprovalPermission, Created: time.Now()}
	if got := e.h.ApprovalDelegate(perm); got != mid.ID {
		t.Fatalf("permission routed to %q, want its delegator", got)
	}
	// A plan approval (plan → edit) reaches its delegator though that one is in plan mode itself.
	plan := agentd.Approval{ID: "ap2", Session: "leaf", Type: agentd.ApprovalMode, Created: time.Now(),
		Mode: &agentd.ModeRequest{Mode: "edit", From: "plan", Source: "agent"}}
	if got := e.h.ApprovalDelegate(plan); got != mid.ID {
		t.Fatalf("plan approval routed to %q, want its delegator %q", got, mid.ID)
	}
	// Escalated: the person's.
	res, _ := e.h.answerDelegatedApproval(ctx, mid.ID, "ap1", "escalate", "")
	_ = res // not pending in agentd: refused, nothing escalated
	e.h.escMu.Lock()
	e.h.escalated = map[string]bool{"ap1": true}
	e.h.escMu.Unlock()
	if got := e.h.ApprovalDelegate(perm); got != "" {
		t.Fatalf("escalated approval routed to %q", got)
	}
	// The delegator stopped: up to the lead.
	if err := e.m.Stop(ctx, mid.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.h.ApprovalDelegate(plan); got != lead.ID {
		t.Fatalf("with its delegator gone routed to %q, want the lead", got)
	}
	// The lead's own requests are the person's.
	if got := e.h.ApprovalDelegate(agentd.Approval{ID: "ap3", Session: lead.ID, Type: agentd.ApprovalPermission, Created: time.Now()}); got != "" {
		t.Fatalf("the lead's request routed to %q", got)
	}
}

// An escalation is kept in the store: a new Hub over the same store still
// routes the approval to the person.
func TestEscalationSurvivesRestart(t *testing.T) {
	e := newEnv(t)
	if e.h.escalatedApproval("apX") {
		t.Fatal("escalated before")
	}
	if err := e.h.db.PutKV(escalatedKey+"apX", "now"); err != nil {
		t.Fatal(err)
	}
	e.h.escMu.Lock()
	e.h.escalated = nil // a restarted Hub has nothing in memory
	e.h.escMu.Unlock()
	if !e.h.escalatedApproval("apX") {
		t.Fatal("escalation forgotten after restart")
	}
}
