package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A new "Lead + workers" team has only its lead started: the sidebar's
// tree, opened on the lead's conversation, lists the planned workers,
// dimmed, until the lead starts real ones.
func TestTreeShowsPlannedTeammates(t *testing.T) {
	a, m := newApp(t, "/board", false)
	task, err := m.CreateTask(t.Context(), client.NewTask{Title: "Planned team", Prompt: "Do it", Template: "lead-workers", ProjectPath: "web",
		Members: []client.Member{{Program: "claude"}, {Program: "codex"}, {Program: "kimi"}}})
	if err != nil {
		t.Fatal(err)
	}
	a.Go("/session/" + task.Lead)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Worker 1 · Codex") || !tt.HasText("Worker 2 · Kimi CLI") {
		t.Fatalf("no planned workers in the tree: %q", tt.Texts())
	}
	if !tt.HasText("Planned") {
		t.Errorf("planned workers are not marked: %q", tt.Texts())
	}
	explained := false
	for _, x := range tt.AccessAll() {
		explained = explained || x.Name == "Worker 1 · Not started yet. The lead starts it when needed."
	}
	if !explained {
		t.Error("planned workers are not explained")
	}
}
