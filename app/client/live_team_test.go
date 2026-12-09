package client

import (
	"encoding/json"
	"testing"
)

// A team member's stored usage is its agent's tokens and cost.
func TestTeamMemberUsage(t *testing.T) {
	var ts TeamStatus
	err := json.Unmarshal([]byte(`{"id":"t1","name":"Passkeys","lead":"s1","members":[
		{"id":"s1","agent":"claude","usage":{"used":1200,"size":200000,"input_tokens":1300,"output_tokens":50,"cached_tokens":1000,"cost":{"amount":0.25,"currency":"USD"}}},
		{"id":"s2","agent":"codex","usage":{"input_tokens":700,"output_tokens":30,"cost":{"amount":3,"currency":"EUR"}}}]}`), &ts)
	if err != nil {
		t.Fatal(err)
	}
	w := &Workspace{}
	(&Live{}).applyTeams(w, teamLayer{teams: []TeamStatus{ts}}, nil, nil)
	if len(w.Agents) != 2 {
		t.Fatalf("agents %+v", w.Agents)
	}
	if a := w.Agents[0]; a.TokensIn != 1300 || a.TokensOut != 50 || a.TokensCached != 1000 || a.CostUSD != 0.25 {
		t.Errorf("lead usage: in %d out %d cached %d cost %v", a.TokensIn, a.TokensOut, a.TokensCached, a.CostUSD)
	}
	// A cost in another currency is not dollars.
	if a := w.Agents[1]; a.TokensIn != 700 || a.TokensOut != 30 || a.CostUSD != 0 {
		t.Errorf("worker usage: in %d out %d cost %v", a.TokensIn, a.TokensOut, a.CostUSD)
	}
}

// A team shows one lead after hand-offs: hand-off history (the Hub since
// 0.0.7) and an older Hub's handed-off lead are history, marked with the
// session that took their work over.
func TestTeamHandoffHistory(t *testing.T) {
	var ts TeamStatus
	err := json.Unmarshal([]byte(`{"id":"t1","lead":"c","members":[
		{"id":"a","agent":"claude","role":"history","parent":"c","status":"handed_off"},
		{"id":"c","agent":"codex","role":"lead","status":"idle","origin":"handoff"},
		{"id":"o","agent":"claude","role":"lead","status":"handed_off"},
		{"id":"n","agent":"codex","role":"lead","parent":"o","status":"idle","origin":"handoff"}]}`), &ts)
	if err != nil {
		t.Fatal(err)
	}
	w := &Workspace{}
	(&Live{}).applyTeams(w, teamLayer{teams: []TeamStatus{ts}}, nil, map[string]AgentdAgent{"codex": {Name: "Codex"}})
	got := map[string]Agent{}
	for _, a := range w.Agents {
		got[a.ID] = a
	}
	if a := got["a"]; a.Role != RoleHistory || a.HandedTo != "c" || a.HandedToName != "Codex" {
		t.Errorf("history %+v", a)
	}
	if a := got["o"]; a.Role != RoleHistory || a.HandedTo != "n" {
		t.Errorf("an older Hub's handed-off lead %+v", a)
	}
	if a := got["c"]; a.Role != RoleLead || a.HandedTo != "" {
		t.Errorf("current lead %+v", a)
	}
}

// Two hand-offs in a row (another program, then another model), as a real
// Hub records them: each earlier conversation is history pointing at the
// one that goes on now, and the team has one lead.
func TestTeamHandoffChain(t *testing.T) {
	var ts TeamStatus
	err := json.Unmarshal([]byte(`{"id":"t1","lead":"b0","members":[
		{"id":"e0","agent":"fakea","role":"history","parent":"36","status":"handed_off","origin":"team"},
		{"id":"36","agent":"fakeb","role":"history","parent":"b0","status":"handed_off","origin":"handoff"},
		{"id":"b0","agent":"fakeb","role":"lead","status":"idle","origin":"handoff"}]}`), &ts)
	if err != nil {
		t.Fatal(err)
	}
	w := &Workspace{}
	(&Live{}).applyTeams(w, teamLayer{teams: []TeamStatus{ts}}, nil, nil)
	leads := 0
	for _, a := range w.Agents {
		switch a.ID {
		case "e0", "36":
			if a.Role != RoleHistory || a.HandedTo != "b0" {
				t.Errorf("%s: role %s handed to %q, want history handed to b0", a.ID, a.Role, a.HandedTo)
			}
		}
		if a.Role == RoleLead {
			leads++
		}
	}
	if leads != 1 {
		t.Errorf("%d leads", leads)
	}
}

// A session's diff (agentd's "Changes", at diff://<session>) is shown as
// "改动" in Chinese, with no address under its title.
func TestDiffDeliverableWords(t *testing.T) {
	old := Language
	Language = "zh"
	defer func() { Language = old }()
	w := &Workspace{}
	(&Live{}).applyTeams(w, teamLayer{dlv: []TeamDeliverable{{ID: "d1", Session: "s1", URL: "diff://s1", Title: "Changes", Kind: "diff", Latest: 1}}}, nil, nil)
	if len(w.Deliverables) != 1 {
		t.Fatalf("deliverables %+v", w.Deliverables)
	}
	if d := w.Deliverables[0]; d.Title != "改动" || d.Path != "" {
		t.Errorf("title %q path %q", d.Title, d.Path)
	}
}

// The name given in Paddock, the presented mark, type, machine and
// missing mark reach the page; the agent's own title is kept beside.
func TestDeliverableFields(t *testing.T) {
	w := &Workspace{}
	(&Live{}).applyTeams(w, teamLayer{dlv: []TeamDeliverable{
		{ID: "d1", Session: "s1", Path: "/w/r.md", Title: "Report", Label: "Weekly", Kind: "markdown", Type: "doc", Presented: true, Missing: true, Device: "local", Latest: 3},
		{ID: "d2", Session: "s2", Path: "/w/t.csv", Kind: "file", Type: "data", Device: "studio", Latest: 1},
	}}, nil, nil)
	if len(w.Deliverables) != 2 {
		t.Fatalf("deliverables %+v", w.Deliverables)
	}
	d := w.Deliverables[0]
	if d.Title != "Weekly" || d.AgentTitle != "Report" || !d.Presented || !d.Missing || d.Device != "" || d.Type != "doc" || d.Version != 3 {
		t.Errorf("d1 %+v", d)
	}
	d = w.Deliverables[1]
	if d.Title != "t.csv" || d.AgentTitle != "" || d.Presented || d.Device != "studio" || DeliverableType(d) != "data" {
		t.Errorf("d2 %+v", d)
	}
}
