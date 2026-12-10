package team

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/worktree"
)

// Auto-merge and the worktree sweep on a real repository:
//   - a worker that reports done with uncommitted work is not merged and
//     its lead is told why;
//   - with a conflict nothing moves and the files are named;
//   - with the team's auto-merge off nothing happens;
//   - a clean branch with commits is merged into the lead's (never main);
//   - its worktree goes on the sweep only once its session has slept a
//     week, its branch stays; the lead's worktree stays;
//   - purging the worker forgets the Hub's memory of it.
func TestAutoMergeAndSweep(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, repo, true)
	lead, _ := e.m.Session(ts.Lead)
	mainHead := gitIn(t, repo, "rev-parse", "main")

	rec := e.h.mergeRecord(w.ID)
	if rec == nil || rec.State != MergeWaiting || !strings.Contains(rec.Reason, "uncommitted") || rec.IntoBranch != lead.Branch {
		t.Fatalf("dirty worker: %+v", rec)
	}
	told := false
	msgs, _ := e.h.db.TeamMessages(ts.ID, 0)
	for _, m := range msgs {
		told = told || (m.To == ts.Lead && strings.Contains(m.Text, "needs merging"))
	}
	if !told {
		t.Errorf("the lead was not told: %+v", msgs)
	}
	var st TeamStatus
	e.get(t, "/v1/teams/"+ts.ID, &st)
	for _, m := range st.Members {
		if m.ID == w.ID && (m.Merge == nil || m.Merge.State != MergeWaiting) {
			t.Errorf("member state %+v", m.Merge)
		}
	}

	// The sweep keeps a dirty worktree, however long it slept.
	if err := e.m.StopIdleSession(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(CleanAfter + time.Hour)
	if r := e.h.Housekeep(ctx, later); len(r.Worktrees) != 0 {
		t.Fatalf("removed a dirty worktree: %+v", r)
	}

	// A conflict: both changed w.txt.
	gitIn(t, w.Worktree, "add", "w.txt")
	gitIn(t, w.Worktree, "commit", "-q", "-m", "work")
	if err := os.WriteFile(filepath.Join(lead.Worktree, "w.txt"), []byte("lead's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, lead.Worktree, "add", "w.txt")
	gitIn(t, lead.Worktree, "commit", "-q", "-m", "lead")
	before := worktree.Head(lead.Worktree)
	x, _ := e.h.db.Session(w.ID)
	if rec, _ := e.h.autoMerge(x); rec == nil || rec.State != MergeWaiting || len(rec.Conflicts) != 1 || rec.Conflicts[0] != "w.txt" {
		t.Fatalf("conflict: %+v", rec)
	}
	if worktree.Head(lead.Worktree) != before {
		t.Error("a conflict moved the lead's branch")
	}
	gitIn(t, lead.Worktree, "reset", "-q", "--hard", "HEAD~1")

	// Off for this team: nothing happens.
	if code := e.putJSON(t, "/v1/teams/"+ts.ID+"/auto-merge", map[string]any{"on": false}, nil); code != 200 {
		t.Fatalf("put %d", code)
	}
	if rec, _ := e.h.autoMerge(x); rec != nil {
		t.Fatalf("merged with auto-merge off: %+v", rec)
	}
	e.putJSON(t, "/v1/teams/"+ts.ID+"/auto-merge", map[string]any{"on": nil}, nil)

	rec, into := e.h.autoMerge(x)
	if rec == nil || rec.State != MergeMerged || into != ts.Lead || rec.Commit != worktree.Head(lead.Worktree) {
		t.Fatalf("merge: %+v %s", rec, into)
	}
	if n, _ := worktree.Ahead(repo, lead.Branch, w.Branch); n != 0 {
		t.Error("not merged into the lead's branch")
	}
	if gitIn(t, repo, "rev-parse", "main") != mainHead {
		t.Error("main moved")
	}

	// The sweep: not before a week asleep; then the worktree goes, its
	// branch and the lead's worktree stay.
	if r := e.h.Housekeep(ctx, time.Now()); len(r.Worktrees) != 0 {
		t.Fatalf("removed a worktree asleep for minutes: %+v", r)
	}
	r := e.h.Housekeep(ctx, later)
	if len(r.Worktrees) != 1 || r.Worktrees[0].Session != w.ID || !r.Worktrees[0].Removed {
		t.Fatalf("sweep %+v", r)
	}
	if _, err := os.Stat(w.Worktree); !os.IsNotExist(err) {
		t.Error("the worktree is still there")
	}
	if b := gitIn(t, repo, "branch", "--list", w.Branch); b == "" {
		t.Error("the branch was deleted")
	}
	if _, err := os.Stat(lead.Worktree); err != nil {
		t.Error("the lead's worktree was removed")
	}

	var use Storage
	e.get(t, "/v1/housekeeping/storage", &use)
	if use.WorktreeCount != 1 || use.Worktrees == 0 || use.Sessions == 0 {
		t.Errorf("storage %+v", use)
	}

	// Purge: the Hub forgets the worker.
	e.h.mu.Lock()
	e.h.caps[w.ID] = true
	e.h.mu.Unlock()
	suggestCache.Store(w.ID, cachedSuggestion{})
	soloBus.Store(busKey{e.h, w.ID}, true)
	if _, err := e.h.Delete(ctx, w.ID, true); err != nil {
		t.Fatal(err)
	}
	e.h.mu.Lock()
	_, c := e.h.caps[w.ID]
	_, s := e.h.state[w.ID]
	e.h.mu.Unlock()
	_, sg := suggestCache.Load(w.ID)
	_, sb := soloBus.Load(busKey{e.h, w.ID})
	if c || s || sg || sb || e.h.mergeRecord(w.ID) != nil {
		t.Errorf("kept after purge: caps %v state %v suggest %v solo %v merge %v", c, s, sg, sb, e.h.mergeRecord(w.ID) != nil)
	}
}
