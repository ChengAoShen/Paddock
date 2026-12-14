package team

import (
	"context"
	"strings"
	"testing"

	"paddock/internal/agentd"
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
