package nui

import (
	"testing"

	"paddock/app/client"
)

// The owner's case: a project with several agents at work, some of them
// in a team whose task names no listed project (a worktree read as a
// project, a team made by a conversation), some under another agent, some
// in no project at all. With the project chosen, every agent of it stays
// on the board; the rest go under Unsorted, never nowhere.
func TestBoardProjects(t *testing.T) {
	w := &client.Workspace{
		Projects: []client.Project{
			{ID: "p:/src/app", Name: "app", Path: "/src/app"},
			{ID: "p:/src", Name: "src", Path: "/src"},
		},
		Tasks: []client.Task{
			{ID: "team", ProjectID: "p:/src/app", Lead: "lead"},
			{ID: "wt", ProjectID: "p:/src/app/.paddock/worktrees/x", Lead: "wlead"},
			{ID: "none", ProjectID: "", Lead: "solo"},
			{ID: "away", ProjectID: "", Lead: "far"},
		},
		Agents: []client.Agent{
			{ID: "lead", TaskID: "team", Dir: "/src/app/.paddock/worktrees/lead"},
			{ID: "mate", TaskID: "team", ParentID: "lead", Dir: "/elsewhere"},
			{ID: "wlead", TaskID: "wt", Dir: "/src/app/.paddock/worktrees/x"},
			{ID: "sub", TaskID: "gone", ParentID: "wlead"},
			{ID: "solo", TaskID: "none", Dir: "/src/app/internal"},
			{ID: "far", TaskID: "away", Dir: "/tmp/x"},
			{ID: "near", TaskID: "away", Dir: "/src/lib"},
		},
	}
	po := NewBoardProjects(w)
	want := map[string]string{"lead": "p:/src/app", "mate": "p:/src/app", "wlead": "p:/src/app", "sub": "p:/src/app",
		"solo": "p:/src/app", "far": NoProject, "near": "p:/src"}
	for _, a := range w.Agents {
		if got := po.Agent(a); got != want[a.ID] {
			t.Errorf("%s: project %q, want %q", a.ID, got, want[a.ID])
		}
	}
	if got := po.Task(w.Tasks[1]); got != "p:/src/app" {
		t.Errorf("worktree task in %q", got)
	}
	if got := po.Task(w.Tasks[3]); got != "p:/src" {
		t.Errorf("task of a lead in no project goes by its other agents: %q", got)
	}
	keep := BoardFilters{Project: []string{"p:/src/app"}}.Keep(w)
	n := 0
	for _, a := range w.Agents {
		if keep(a) {
			n++
		}
	}
	if n != 5 {
		t.Errorf("the project keeps %d agents, want 5", n)
	}
	keep = BoardFilters{Project: []string{NoProject}}.Keep(w)
	if !keep(w.Agents[5]) || keep(w.Agents[0]) {
		t.Error("Unsorted keeps the agents in no project only")
	}
}
