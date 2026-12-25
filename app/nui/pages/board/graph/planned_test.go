package graph

import (
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// A new "Lead + workers" team has only its lead started: the workers it
// was set up with show on the graph as planned, dimmed, under the lead,
// and open nothing.
func TestGraphShowsPlannedTeammates(t *testing.T) {
	m := sample.New(false)
	a, _ := nuitest.App(t, m, "en", "/board")
	SetPrefs(a, func(p *Prefs) { p.Base = "open" }) // every tree opened, as the person may have it
	task, err := m.CreateTask(t.Context(), client.NewTask{Title: "Planned team", Prompt: "Do it", Template: "lead-workers", ProjectPath: "web",
		Members: []client.Member{{Program: "claude"}, {Program: "codex"}, {Program: "kimi"}}})
	if err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	tt, _ := open(t, a, 1440, 900)
	nuitest.Want(t, tt, "Worker 1", "Worker 2", "Planned")
	if w := mustWS(t, m); len(w.Tasks) == 0 || w.Tasks[0].ID != task.ID {
		t.Fatalf("the new team is not first: %+v", w.Tasks)
	}
	// A click on a placeholder opens nothing.
	nuitest.Click(t, tt, "Worker 1")
	frames(tt, 40, 16*time.Millisecond)
	if p := a.Router.Path(); p != "/board" {
		t.Errorf("a planned teammate opened %q", p)
	}
}
