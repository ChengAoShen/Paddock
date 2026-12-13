package team

import (
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agents"
	"paddock/internal/store"
)

// GET /v1/snapshot: a finished single-agent team is one task with its lead,
// every state from internal/agents, and the team's legacy state agrees.
func TestSnapshotTeam(t *testing.T) {
	e := newEnv(t)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Snap", Description: acptest.Script(acptest.Step{Say: "ok"}), Dir: t.TempDir(),
		Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	e.idle(t, ts.Lead, 1)

	var snap Snapshot
	e.get(t, "/v1/snapshot", &snap)
	if snap.Version != SnapshotVersion {
		t.Fatalf("version %d", snap.Version)
	}
	var lead *agents.Agent
	for i := range snap.Agents {
		if snap.Agents[i].ID == ts.Lead {
			lead = &snap.Agents[i]
		}
	}
	if lead == nil {
		t.Fatalf("lead %s not in snapshot: %+v", ts.Lead, snap.Agents)
	}
	if lead.Role != agents.RoleLead || lead.State != agents.Idle {
		t.Errorf("lead = %s/%s, want lead/idle", lead.Role, lead.State)
	}
	var task *agents.Task
	for i := range snap.Tasks {
		if snap.Tasks[i].Lead == ts.Lead {
			task = &snap.Tasks[i]
		}
	}
	if task == nil {
		t.Fatalf("no task led by %s: %+v", ts.Lead, snap.Tasks)
	}
	if task.State != agents.Idle && task.State != agents.Done {
		t.Errorf("task state %s", task.State)
	}
	var now TeamStatus
	e.get(t, "/v1/teams/"+ts.ID, &now)
	if now.State != "idle" && now.State != "done" {
		t.Errorf("TeamStatus.State = %q", now.State)
	}
}

// teamState keeps the board's words (working, waiting, attention, done,
// idle). Behavior changes against team_status.go before B2 are the
// contradictions chosen in B1: 矛盾 5, 8 and helpers/background counting.
func TestTeamStateLegacyWords(t *testing.T) {
	ag := func(r agents.Role, s agents.State) agents.Agent { return agents.Agent{Role: r, State: s} }
	cases := []struct {
		name          string
		members       []agents.Agent
		done, waiting bool
		want          string
	}{
		{"approval", []agents.Agent{{Role: agents.RoleLead, State: agents.NeedsYou, Waiting: 1}}, false, true, "waiting"},
		{"blocked report", []agents.Agent{ag(agents.RoleLead, agents.NeedsYou)}, false, false, "attention"},
		{"error", []agents.Agent{ag(agents.RoleLead, agents.Error)}, false, false, "attention"},
		{"running", []agents.Agent{ag(agents.RoleLead, agents.Running)}, false, false, "working"},
		{"starting", []agents.Agent{ag(agents.RoleLead, agents.Starting)}, false, false, "working"},
		{"lead done", []agents.Agent{ag(agents.RoleLead, agents.Idle)}, true, false, "done"},
		{"idle", []agents.Agent{ag(agents.RoleLead, agents.Idle)}, false, false, "idle"},
		{"all stopped", []agents.Agent{ag(agents.RoleLead, agents.Stopped)}, false, false, "idle"},
		// 矛盾 8: a member needing you outranks the lead's done (was: done).
		{"矛盾8 needs before done", []agents.Agent{ag(agents.RoleLead, agents.Idle), {Role: agents.RoleWorker, State: agents.NeedsYou, Waiting: 1}}, true, true, "waiting"},
		// 矛盾 3: idle with background tasks is working (was: idle).
		{"矛盾3 background", []agents.Agent{{Role: agents.RoleLead, State: agents.Idle, Background: 1}}, false, false, "working"},
	}
	for _, c := range cases {
		if got := teamState(c.members, c.done, c.waiting); got != c.want {
			t.Errorf("%s: teamState = %q, want %q", c.name, got, c.want)
		}
	}
}

// 矛盾 19: TeamStatus.State counts members only, as before B2. A team whose
// lead reported done stays "done" with a failed and a stuck "running"
// sub-agent row (such rows never go away).
func TestTeamStatusIgnoresSubagents(t *testing.T) {
	e := newEnv(t)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Subs", Description: acptest.Script(acptest.Step{Say: "ok"}), Dir: t.TempDir(),
		Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	e.idle(t, ts.Lead, 1)
	for id, st := range map[string]string{"sub-failed": "error", "sub-stuck": "running"} {
		if err := e.h.db.PutSession(store.Session{ID: ts.Lead + ":" + id, Team: ts.ID, Parent: ts.Lead, Kind: store.KindSubagent, Status: st}); err != nil {
			t.Fatal(err)
		}
	}
	state := func() string {
		t.Helper()
		var out TeamStatus
		e.get(t, "/v1/teams/"+ts.ID, &out)
		return out.State
	}
	if got := state(); got != "idle" {
		t.Errorf("idle lead with sub-agent rows: state %q, want idle", got)
	}
	if _, err := e.h.db.UpdateTeam(ts.ID, func(x *store.Team) { x.Status = "done" }); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != "done" {
		t.Errorf("lead reported done: state %q, want done", got)
	}
}
