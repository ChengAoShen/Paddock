package graph

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// A new "Lead + workers" team has only its lead started: the workers it
// was set up with show on the graph as planned, dimmed, under the lead,
// and open nothing.
func TestGraphShowsPlannedTeammates(t *testing.T) {
	client.SetLanguage("en", true)
	nui.SetLang("en")
	m := sample.New(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(a.Close)

	pageStateOf(a).prefsNow = defaultPrefs()
	pageStateOf(a).prefsVer++

	SetSearch(a, "", 0)
	SetPrefs(a, func(p *Prefs) { p.Base = "open" }) // every tree opened, as the person may have it

	task, err := m.CreateTask(t.Context(), client.NewTask{Title: "Planned team", Prompt: "Do it", Template: "lead-workers", ProjectPath: "web",
		Members: []client.Member{{Program: "claude"}, {Program: "codex"}, {Program: "kimi"}}})
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 4, 16*time.Millisecond)
	for _, s := range []string{"Worker 1", "Worker 2", "Planned"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q on the graph: %q", s, tt.Texts())
		}
	}
	if w, _ := m.Workspace(t.Context()); len(w.Tasks) == 0 || w.Tasks[0].ID != task.ID {
		t.Fatalf("the new team is not first: %+v", w.Tasks)
	}
	// A click on a placeholder opens nothing.
	if err := tt.Click("Worker 1"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 40, 16*time.Millisecond)
	if p := a.Router.Path(); p != "/board" {
		t.Errorf("a planned teammate opened %q", p)
	}
}
