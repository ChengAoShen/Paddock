package team

import (
	"context"
	"os"
	"paddock/internal/worktree"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Auto-merge on a real repository:
//   - a worker that reports done with uncommitted work is not merged and
//     its lead is told why;
//   - with a conflict nothing moves and the files are named;
//   - with the team's auto-merge off nothing happens;
//   - a clean branch with commits is merged into the lead's (never main);
//   - purging the worker forgets the Hub's memory of it.
//
// (The worktree rules that then remove it: internal/checkout.)
func TestAutoMerge(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, repo, true)
	lead, _ := e.m.Session(ts.Lead)
	mainHead := gitIn(t, repo, "rev-parse", "main")

	rec := e.h.MergeRecordOf(w.ID)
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

	if err := e.m.StopIdleSession(ctx, w.ID); err != nil {
		t.Fatal(err)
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
	if rec, _ := e.h.AutoMerge(x); rec == nil || rec.State != MergeWaiting || len(rec.Conflicts) != 1 || rec.Conflicts[0] != "w.txt" {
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
	if rec, _ := e.h.AutoMerge(x); rec != nil {
		t.Fatalf("merged with auto-merge off: %+v", rec)
	}
	e.putJSON(t, "/v1/teams/"+ts.ID+"/auto-merge", map[string]any{"on": nil}, nil)

	rec, into := e.h.AutoMerge(x)
	if rec == nil || rec.State != MergeMerged || into != ts.Lead || rec.Commit != worktree.Head(lead.Worktree) {
		t.Fatalf("merge: %+v %s", rec, into)
	}
	if n, _ := worktree.Ahead(repo, lead.Branch, w.Branch); n != 0 {
		t.Error("not merged into the lead's branch")
	}
	if gitIn(t, repo, "rev-parse", "main") != mainHead {
		t.Error("main moved")
	}

	// Purge: the Hub forgets the worker.
	e.h.mu.Lock()
	e.h.caps[w.ID] = true
	e.h.mu.Unlock()
	var forgot string
	e.h.OnForget(func(id string) { forgot = id }) // a part's, e.g. a split suggestion
	busSet.Store(busKey{e.h, w.ID}, "solo")
	if _, err := e.h.Delete(ctx, w.ID, true); err != nil {
		t.Fatal(err)
	}
	e.h.mu.Lock()
	_, c := e.h.caps[w.ID]
	_, s := e.h.state[w.ID]
	e.h.mu.Unlock()
	sg := forgot != w.ID
	_, sb := busSet.Load(busKey{e.h, w.ID})
	if c || s || sg || sb || e.h.MergeRecordOf(w.ID) != nil {
		t.Errorf("kept after purge: caps %v state %v suggest %v solo %v merge %v", c, s, sg, sb, e.h.MergeRecordOf(w.ID) != nil)
	}
}

// The merge op goes through the same merge (mergeInto): a conflict leaves
// both branches alone and the target is asked to resolve just that, with
// a snapshot commit; it is never told to merge what Paddock merged.
func TestMergeOpConflictAsksTarget(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ts, w := delegatedTeam(t, e, repo, true)
	lead, _ := e.m.Session(ts.Lead)
	gitIn(t, w.Worktree, "add", "w.txt")
	gitIn(t, w.Worktree, "commit", "-q", "-m", "work")
	if err := os.WriteFile(filepath.Join(lead.Worktree, "w.txt"), []byte("lead's\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, lead.Worktree, "add", "w.txt")
	gitIn(t, lead.Worktree, "commit", "-q", "-m", "lead")
	before := worktree.Head(lead.Worktree)
	var mr OpResult
	e.post(t, "/v1/teams/"+ts.ID+"/merge", MergeRequest{Sessions: []string{w.ID}}, &mr)
	if mr.Session != ts.Lead {
		t.Fatalf("merge into %+v", mr)
	}
	if worktree.Head(lead.Worktree) != before {
		t.Error("a conflict moved the lead's branch")
	}
	if rec := e.h.MergeRecordOf(w.ID); rec == nil || rec.State != MergeWaiting || len(rec.Conflicts) != 1 {
		t.Errorf("record %+v", rec)
	}
	waitFor(t, "resolve prompt", 20*time.Second, func() bool {
		e.h.Flush()
		hist, _ := e.h.db.History(ts.Lead)
		for _, m := range hist {
			if m.Role == "user" && strings.Contains(m.Text(), "[Paddock team] Merging work") {
				if !strings.Contains(m.Text(), "could not merge") || !strings.Contains(m.Text(), "conflicts in w.txt") || !strings.Contains(m.Text(), "commit ") {
					t.Errorf("prompt %q", m.Text())
				}
				return true
			}
		}
		return false
	})
}
