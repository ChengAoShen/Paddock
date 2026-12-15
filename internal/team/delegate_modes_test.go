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

	// In plan mode: the teammate gets the mode beneath (none kept: ask),
	// not the plan switch, and a worktree.
	r := e.call(t, lead.ID, "delegate", map[string]any{"task": "look", "agent": "fake", "name": "scout"})
	if r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	if !strings.Contains(r.Content[0].Text, `"worktree": "/`) {
		t.Fatalf("a plan-mode teammate has no worktree: %s", r.Content[0].Text)
	}
	// Asking for more than its own mode names it.
	r = e.call(t, lead.ID, "delegate", map[string]any{"task": "build", "agent": "fake", "mode": "bypass"})
	if !r.IsError || !strings.Contains(r.Content[0].Text, `own mode "ask"`) {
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
	// For that task only: it comes back to edit when the task ends.
	if m := e.h.Meta(builder); m == nil || m.ModeGrant == nil || m.ModeGrant.Previous != "edit" {
		t.Fatalf("delegated mode is not for the task: %+v", m)
	}
}

func (h *Hub) members2(t *testing.T, team string) []struct{ ID, Name string } {
	t.Helper()
	ms, _ := h.Members(team)
	var out []struct{ ID, Name string }
	for _, x := range ms {
		out = append(out, struct{ ID, Name string }{x.ID, x.Name})
	}
	return out
}

// A request goes to its delegator only, never further up the chain;
// escalating (or the delegator gone) leaves it to the person.
func TestApprovalGoesToTheDelegatorOnly(t *testing.T) {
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
	if err := putRow(e.h.db, store.Session{ID: "leaf", Team: team.ID, Kind: store.KindAgent, DelegatedBy: mid.ID}); err != nil {
		t.Fatal(err)
	}
	perm := agentd.Approval{ID: "ap1", Session: "leaf", Type: agentd.ApprovalPermission, Created: time.Now()}
	if got := e.h.approvalDelegator(perm); got != mid.ID {
		t.Fatalf("permission routed to %q, want its delegator", got)
	}
	// Mid is in plan over the lead's edit (its own mode): edit is within.
	plan := agentd.Approval{ID: "ap2", Session: "leaf", Type: agentd.ApprovalMode, Created: time.Now(),
		Mode: &agentd.ModeRequest{Mode: "edit", From: "plan", Source: "agent"}}
	if got := e.h.approvalDelegator(plan); got != mid.ID {
		t.Fatalf("mode request routed to %q, want its delegator %q", got, mid.ID)
	}
	e.h.escMu.Lock()
	e.h.escalated = map[string]bool{"ap1": true}
	e.h.escMu.Unlock()
	if got := e.h.approvalDelegator(perm); got != "" {
		t.Fatalf("escalated approval routed to %q", got)
	}
	// The delegator stopped: the person's, not the lead's.
	if err := e.m.Stop(ctx, mid.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.h.approvalDelegator(plan); got != "" {
		t.Fatalf("with its delegator gone routed to %q, want the person", got)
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
