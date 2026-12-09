package team

import (
	"context"
	"testing"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// A conversation on its own gets the solo tools, a team made to have
// several (lead_workers) the team's, and a lone agent the team's once a
// teammate joins.
func TestToolset(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	set := func(id string) string {
		t.Helper()
		r, err := e.h.Call(ctx, id, mcpbus.ToolsetCall, args(map[string]any{}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Joined()
	}
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, meta.ID, 0)
	if got := set(meta.ID); got != mcpbus.SetSolo {
		t.Errorf("a conversation alone: %q", got)
	}
	ts, err := e.h.CreateTeam(ctx, CreateTeamRequest{Dir: t.TempDir(), Lead: MemberSpec{Agent: "fake"}})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 0)
	if got := set(ts.Lead); got != mcpbus.SetSolo {
		t.Errorf("a single team's lead: %q", got)
	}
	// A teammate joins: the lead's set is the team's.
	lead, _ := e.h.db.Session(ts.Lead)
	if _, err := e.h.db.UpdateSession(meta.ID, func(x *store.Session) { x.Team = lead.Team }); err != nil {
		t.Fatal(err)
	}
	if got := set(ts.Lead); got != mcpbus.SetTeam {
		t.Errorf("with a teammate: %q", got)
	}
	lw, err := e.h.CreateTeam(ctx, CreateTeamRequest{Dir: t.TempDir(), Template: TemplateLead, Description: "PDT:hi", Lead: MemberSpec{Agent: "fake"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := set(lw.Lead); got != mcpbus.SetTeam {
		t.Errorf("lead_workers lead: %q", got)
	}
}
