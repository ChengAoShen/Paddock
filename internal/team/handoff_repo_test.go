package team

import (
	"context"
	"path/filepath"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
)

// A conversation in its own worktree, handed off: the successor works in
// the same worktree and is of the same repository, so an agent added from
// it gets a worktree beside it (under the repository's worktrees folder,
// not inside the old worktree) and no second project appears.
func TestHandoffKeepsRepo(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	repo := gitRepo(t)
	old, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: repo, Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, old.ID, 0)
	if old.Repo == "" || old.Worktree == "" {
		t.Fatalf("no worktree: %+v", old)
	}

	var hr OpResult
	e.post(t, "/v1/sessions/"+old.ID+"/handoff", HandoffRequest{Agent: "fake2", How: "history"}, &hr)
	e.idle(t, hr.Session, 0)
	nm, err := e.m.Session(hr.Session)
	if err != nil {
		t.Fatal(err)
	}
	if nm.Dir != old.Dir || nm.Repo != old.Repo || nm.Worktree != old.Worktree || nm.Branch != old.Branch || nm.Checkout != old.Checkout {
		t.Fatalf("successor %+v\nold %+v", nm, old)
	}
	if row, _ := e.h.db.Session(hr.Session); row.Repo != old.Repo || row.Worktree != old.Worktree || row.Branch != old.Branch {
		t.Fatalf("successor row %+v", row)
	}

	var out struct {
		Session string `json:"session"`
	}
	e.post(t, "/v1/sessions/"+hr.Session+"/delegate", DelegateRequest{Task: acptest.Script(acptest.Step{Say: "on it"}), Agent: "fake", Name: "Helper"}, &out)
	added, err := e.m.Session(out.Session)
	if err != nil {
		t.Fatal(err)
	}
	if added.Worktree == "" || filepath.Dir(added.Worktree) != filepath.Dir(old.Worktree) || !samePath(added.Repo, old.Repo) {
		t.Fatalf("added agent's worktree %q (repo %q); want beside %q (repo %q)", added.Worktree, added.Repo, old.Worktree, old.Repo)
	}
	ps, err := e.h.db.Projects()
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 {
		t.Fatalf("projects %+v; want the one repository", ps)
	}
}

func samePath(a, b string) bool {
	ra, _ := filepath.EvalSymlinks(a)
	rb, _ := filepath.EvalSymlinks(b)
	return ra != "" && ra == rb
}
