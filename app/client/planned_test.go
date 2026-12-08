package client

import (
	"encoding/json"
	"testing"
)

// The roster a lead-workers team keeps in its settings becomes its planned
// teammates, and those a real worker took the place of are not planned.
func TestRosterAndStillPlanned(t *testing.T) {
	set := json.RawMessage(`{"auto_approve":true,"roster":[{"agent":"codex","model":"gpt-6.2-sol","name":"Backend"},{"agent":"claude","role":"reviewer"}]}`)
	got := rosterOf(set, func(s string) string { return "P:" + s }, func(s string) string { return "I:" + s })
	if len(got) != 2 || got[0].Name != "Backend" || got[0].ProgramName != "P:codex" || got[1].Label() != "reviewer" {
		t.Fatalf("roster %+v", got)
	}
	if rosterOf(nil, nil, nil) != nil {
		t.Fatal("no settings, no roster")
	}
	task := Task{ID: "t", Lead: "l", Planned: got}
	w := &Workspace{Tasks: []Task{task}, Agents: []Agent{{ID: "l", TaskID: "t", Role: RoleLead, Program: "claude"}}}
	if n := len(StillPlanned(w, task)); n != 2 {
		t.Fatalf("both are planned while only the lead runs: %d", n)
	}
	w.Agents = append(w.Agents, Agent{ID: "w", TaskID: "t", Role: RoleWorker, Program: "codex", Name: "backend"})
	if left := StillPlanned(w, task); len(left) != 1 || left[0].Role != "reviewer" {
		t.Fatalf("Backend started by name: %+v", left)
	}
}
