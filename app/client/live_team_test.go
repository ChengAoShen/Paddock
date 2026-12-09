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
