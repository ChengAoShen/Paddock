package board

import (
	"testing"

	"paddock/app/client"
)

// A column card says its role once, in the page's words: a real board
// showed "Lead  lead".
func TestCardWords(t *testing.T) {
	if n, r := cardWords(client.Agent{Name: "lead", Role: client.RoleLead}); n != "Lead" || r != "" {
		t.Errorf("lead: %q %q", n, r)
	}
	if n, r := cardWords(client.Agent{Name: "calc", Role: client.Role("worker")}); n != "calc" || r != "worker" {
		t.Errorf("worker: %q %q", n, r)
	}
}

// A timeline row of a team's lead names the team, not "Lead" (a real
// board's every row read "主控"); a named agent keeps its name.
func TestTimelineRowName(t *testing.T) {
	w := &client.Workspace{Tasks: []client.Task{{ID: "t1", Title: "conv 7"}}}
	if n := rowName(w, client.Agent{Name: "lead", Role: client.RoleLead, TaskID: "t1"}); n != "conv 7" {
		t.Errorf("lead: %q", n)
	}
	if n := rowName(w, client.Agent{Name: "calc", Role: client.Role("worker"), TaskID: "t1"}); n != "calc" {
		t.Errorf("worker: %q", n)
	}
}
