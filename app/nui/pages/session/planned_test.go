package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A new "Lead + workers" team has only its lead started: the session's
// agent tree lists the planned workers, dimmed, until the lead starts
// real ones.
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
	if !tt.HasText("Not started yet: the lead starts it when it hands out work") {
		t.Errorf("planned workers are not explained: %q", tt.Texts())
	}
}
