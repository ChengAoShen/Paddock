package team

import (
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
)

// A team made with a mode for each agent (Paddock's ids, as the New task
// page sends them) starts every agent in its own; a teammate the lead
// delegates to later takes the mode given to its program's row, else the
// lead's.
func TestTeamAgentsStartInTheirModes(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	say := acptest.Script(acptest.Step{Say: "ok"})
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Versions", Description: say, Dir: repo, Template: TemplateVersions,
		Lead: MemberSpec{Agent: "fake", Mode: "plan"}, Workers: []MemberSpec{{Agent: "fake", Mode: "edit"}, {Agent: "fake2", Mode: "bypass"}}}, &ts)
	want := map[string]string{}
	for _, m := range ts.Members {
		switch {
		case m.ID == ts.Lead:
			want[m.ID] = agentd.ModePlan
		case m.Agent == "fake":
			want[m.ID] = agentd.ModeEdit
		case m.Agent == "fake2":
			want[m.ID] = agentd.ModeBypass
		}
	}
	if len(want) != 3 {
		t.Fatalf("members %+v", ts.Members)
	}
	for id, pm := range want {
		e.idle(t, id, 0)
		if meta, _ := e.m.Session(id); meta.PermissionMode != pm {
			t.Errorf("%s (%s): %q, want %q", id, meta.Agent, meta.PermissionMode, pm)
		}
	}

	// Lead + workers: the workers are suggestions; the one delegated to
	// takes its row's mode.
	script := acptest.Script(
		acptest.Step{Tool: "delegate", Args: args(map[string]string{"task": say, "agent": "fake2", "name": "bob"})},
		acptest.Step{Tool: "delegate", Args: args(map[string]string{"task": say, "agent": "fake", "name": "alice"})},
	)
	var lw TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Lead", Description: script, Dir: repo, Template: TemplateLead,
		Lead: MemberSpec{Agent: "fake", Mode: "ask"}, Workers: []MemberSpec{{Agent: "fake2", Role: "worker", Mode: "edit"}}}, &lw)
	e.idle(t, lw.Lead, 1)
	e.get(t, "/v1/teams/"+lw.ID, &lw)
	got := map[string]string{}
	for _, m := range lw.Members {
		if m.ID != lw.Lead {
			meta, _ := e.m.Session(m.ID)
			got[m.Name] = meta.PermissionMode
		}
	}
	if got["bob"] != agentd.ModeEdit || got["alice"] != agentd.ModeAsk {
		t.Fatalf("delegated modes %v", got)
	}
}
