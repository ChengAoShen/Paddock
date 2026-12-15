package checkout

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"paddock/internal/agentd"
)

// A project's worktrees list Paddock's (with state, branch, ahead/behind,
// uncommitted count) and Claude Code's; archiving moves one to archived;
// the setup state carries the last run.
func TestProjectWorktrees(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	p, err := e.h.Store().ProjectFor(repo)
	if err != nil {
		t.Fatal(err)
	}
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: repo, Worktree: true, Title: "Fix login"})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, meta.ID, 0)
	if err := os.WriteFile(filepath.Join(meta.Worktree, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, meta.Worktree, "add", "a.txt")
	gitIn(t, meta.Worktree, "commit", "-q", "-m", "a")
	if err := os.WriteFile(filepath.Join(meta.Worktree, "b.txt"), []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cc := filepath.Join(repo, ".claude", "worktrees", "agent-1")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "worktree-agent-1", cc)

	var pw ProjectWorktrees
	e.get(t, "/v1/projects/"+p.ID+"/worktrees", &pw)
	var mine, claude *ProjectWorktree
	for i := range pw.Worktrees {
		switch pw.Worktrees[i].Kind {
		case "paddock":
			mine = &pw.Worktrees[i]
		case "claude":
			claude = &pw.Worktrees[i]
		}
	}
	if mine == nil || claude == nil {
		t.Fatalf("worktrees %+v", pw.Worktrees)
	}
	if mine.Session != meta.ID || mine.Branch != meta.Branch || mine.State == WTArchived || mine.Ahead != 1 || mine.Changes != 1 || !mine.Exists {
		t.Fatalf("paddock row %+v", *mine)
	}
	if claude.Branch != "worktree-agent-1" || claude.State != WTIdle {
		t.Fatalf("claude row %+v", *claude)
	}

	if err := os.Remove(filepath.Join(meta.Worktree, "b.txt")); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Stop(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	if code, body := e.postStatus(t, "/v1/sessions/"+meta.ID+"/worktree/archive", map[string]any{}); code != 200 {
		t.Fatalf("archive: %d %s", code, body)
	}
	pw = ProjectWorktrees{}
	e.get(t, "/v1/projects/"+p.ID+"/worktrees", &pw)
	for _, w := range pw.Worktrees {
		if w.Session == meta.ID && (w.State != WTArchived || w.Exists || w.Ahead != 1) {
			t.Fatalf("archived row %+v", w)
		}
	}

	var st ProjectSetupState
	e.get(t, "/v1/projects/"+p.ID+"/setup", &st)
	if st.Command != "" || st.Last != nil {
		t.Fatalf("setup with none %+v", st)
	}
}
