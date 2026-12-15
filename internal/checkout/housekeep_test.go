package checkout

import (
	"context"
	"os"
	"paddock/internal/team"
	"path/filepath"
	"testing"
	"time"

	"paddock/internal/store"
)

// A deliverable changed in a worktree after Paddock saved it keeps the
// worktree.
func TestUnsavedDeliverableKeepsWorktree(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	f := filepath.Join(dir, "out.md")
	if err := os.WriteFile(f, []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	row := store.Session{ID: "s1", Team: "t1"}
	if _, err := e.h.DeliverFile(row, f, "out", "present"); err != nil {
		t.Fatal(err)
	}
	if e.co.unsavedDeliverables("s1", dir) {
		t.Fatal("a saved deliverable counted as unsaved")
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(f, later, later); err != nil {
		t.Fatal(err)
	}
	if !e.co.unsavedDeliverables("s1", dir) {
		t.Error("a changed deliverable counted as saved")
	}
	if e.co.unsavedDeliverables("s1", t.TempDir()) {
		t.Error("a deliverable elsewhere counted")
	}
}

// The worktree rules on a real repository (auto-merge itself: internal/team):
//   - a worker's dirty worktree is kept, however long it slept;
//   - once merged and its agent process gone, its worktree and its branch
//     go by the default rule after the quiet hour; the lead's stays.
func TestMergedWorktreeSwept(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, repo, true)
	lead, _ := e.m.Session(ts.Lead)

	// The sweep keeps a dirty worktree, however long it slept.
	if err := e.m.StopIdleSession(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(InactiveFor + time.Hour)
	if r := e.co.Housekeep(ctx, later); len(r.Worktrees) != 0 {
		t.Fatalf("removed a dirty worktree: %+v", r)
	}

	gitIn(t, w.Worktree, "add", "w.txt")
	gitIn(t, w.Worktree, "commit", "-q", "-m", "work")
	x, _ := e.h.Store().Session(w.ID)
	if rec, _ := e.h.AutoMerge(x); rec == nil || rec.State != team.MergeMerged {
		t.Fatalf("merge: %+v", rec)
	}

	// Merged and asleep: not within the quiet hour; after it the worktree
	// and its branch go by the default rule; the lead's (idle) stays.
	if r := e.co.Housekeep(ctx, time.Now()); len(r.Worktrees) != 0 {
		t.Fatalf("removed within the quiet hour: %+v", r)
	}
	r := e.co.Housekeep(ctx, time.Now().Add(QuietFor+time.Minute))
	if len(r.Worktrees) != 1 || r.Worktrees[0].Session != w.ID || !r.Worktrees[0].Removed {
		t.Fatalf("sweep %+v", r)
	}
	if _, err := os.Stat(w.Worktree); !os.IsNotExist(err) {
		t.Error("the worktree is still there")
	}
	if b := gitIn(t, repo, "branch", "--list", w.Branch); b != "" {
		t.Errorf("the merged branch was kept: %q", b)
	}
	if _, err := os.Stat(lead.Worktree); err != nil {
		t.Error("the lead's worktree was removed")
	}

	var use Storage
	e.get(t, "/v1/housekeeping/storage", &use)
	if use.WorktreeCount != 1 || use.Worktrees == 0 || use.Sessions == 0 {
		t.Errorf("storage %+v", use)
	}
}
