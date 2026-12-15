package team

import (
	"context"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
)

// A conversation in a repository that delegates makes a team of its own:
// the team's task belongs to the repository's project, as a team started
// from the New menu does (the board files it under that project).
func TestEnsureTeamKeepsProject(t *testing.T) {
	e := newEnv(t)
	repo := gitRepo(t)
	meta, err := e.m.Create(context.Background(), agentd.CreateRequest{Agent: "fake", Dir: repo})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, meta.ID, 0)
	var out struct {
		Session string `json:"session"`
	}
	e.post(t, "/v1/sessions/"+meta.ID+"/delegate", DelegateRequest{Task: acptest.Script(acptest.Step{Say: "on it"}), Agent: "fake2"}, &out)
	lead, err := e.h.db.Session(meta.ID)
	if err != nil || lead.Team == "" {
		t.Fatalf("lead %+v %v", lead, err)
	}
	tm, err := e.h.db.Team(lead.Team)
	if err != nil {
		t.Fatal(err)
	}
	task, err := e.h.db.Task(tm.TaskID())
	if err != nil {
		t.Fatal(err)
	}
	if task.Project == "" {
		t.Fatalf("the team's task has no project (session repo %q)", lead.Repo)
	}
}
