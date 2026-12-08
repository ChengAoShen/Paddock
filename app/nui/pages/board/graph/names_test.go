package graph

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// Two agents of the same name are told apart in the question by their
// program and task: never "Put Lead under Lead?".
func TestDistinctNames(t *testing.T) {
	nui.SetLang("en")
	w := &client.Workspace{Tasks: []client.Task{{ID: "t1", Title: "Passkey sign-in"}, {ID: "t2", Title: "Billing page"}}}
	a := client.Agent{ID: "a", TaskID: "t1", Name: "lead", Role: client.RoleLead, ProgramName: "Claude Code"}
	b := client.Agent{ID: "b", TaskID: "t2", Name: "lead", Role: client.RoleLead, ProgramName: "Codex"}
	an, bn := distinctNames(w, a, b)
	if an != "Lead · Claude Code (Passkey sign-in)" || bn != "Lead · Codex (Billing page)" {
		t.Fatalf("%q %q", an, bn)
	}
	b.Name = "Tests"
	if an, bn := distinctNames(w, a, b); an != "Lead" || bn != "Tests" {
		t.Fatalf("distinct names changed: %q %q", an, bn)
	}
}
