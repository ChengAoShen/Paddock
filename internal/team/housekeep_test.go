package team

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// Auto-merge and the worktree sweep on a real repository:
//   - a worker that reports done with uncommitted work is not merged and
//     its lead is told why;
//   - with a conflict nothing moves and the files are named;
//   - with the team's auto-merge off nothing happens;
//   - a clean branch with commits is merged into the lead's (never main);
//   - once merged and its agent process gone, its worktree and its branch
//     go on the next convergence; the lead's worktree stays;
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

	// Merged and asleep: the worktree and its branch go at once; the
	// lead's (idle) stays.
	r := e.h.Housekeep(ctx, time.Now())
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

// The convergence's timers on a real repository: a worker that never
// committed goes an hour after it fell asleep (its branch too); a lead
// with a dirty worktree never goes but shows over the cap; once its work
// is on main it goes after CleanAfter asleep; an orphan folder goes once
// old, a young one stays.
func TestConvergeTimers(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, repo, false)
	lead, _ := e.m.Session(ts.Lead)
	wm, _ := e.m.Session(w.ID)
	now := time.Now()

	// The worker wrote w.txt and never committed: dirty, kept.
	if r := e.h.Housekeep(ctx, now.Add(CleanAfter+time.Hour)); len(r.Worktrees) != 0 {
		t.Fatalf("removed a dirty worktree: %+v", r)
	}
	// Without it the branch is empty: an hour asleep and it goes.
	if err := os.Remove(filepath.Join(wm.Worktree, "w.txt")); err != nil {
		t.Fatal(err)
	}
	if got := e.h.converge(ctx, now); len(got) != 0 {
		t.Fatalf("removed an empty branch asleep for seconds: %+v", got)
	}
	got := e.h.converge(ctx, now.Add(EmptyAfter+time.Minute))
	if len(got) != 1 || got[0].Session != w.ID {
		t.Fatalf("empty branch: %+v", got)
	}
	if b := gitIn(t, repo, "branch", "--list", wm.Branch); b != "" {
		t.Errorf("the empty branch was kept: %q", b)
	}

	// The lead, asleep with uncommitted work: kept, and over a cap of 0.
	if err := e.m.Stop(ctx, ts.Lead); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the lead stopped", 10*time.Second, func() bool {
		m, _ := e.m.Session(ts.Lead)
		return exited(m)
	})
	if err := os.WriteFile(filepath.Join(lead.Worktree, "l.txt"), []byte("lead\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inactiveCap = 0
	defer func() { inactiveCap = InactiveCap }()
	r := e.h.Housekeep(ctx, now.Add(CleanAfter+time.Hour))
	if len(r.Worktrees) != 0 || len(r.OverCap) != 1 {
		t.Fatalf("a dirty lead: %+v", r)
	}
	inactiveCap = InactiveCap

	// Committed and on main: kept for CleanAfter, then it goes.
	gitIn(t, lead.Worktree, "add", "l.txt")
	gitIn(t, lead.Worktree, "commit", "-q", "-m", "lead's work")
	gitIn(t, repo, "merge", "-q", "--ff-only", lead.Branch)
	if got := e.h.converge(ctx, now.Add(EmptyAfter+time.Minute)); len(got) != 0 {
		t.Fatalf("removed a lead asleep for an hour: %+v", got)
	}
	// An orphan folder: an old one goes, a young one stays.
	dir := filepath.Dir(lead.Worktree)
	old, young := filepath.Join(dir, "old-orphan"), filepath.Join(dir, "young-orphan")
	for _, d := range []string{old, young} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Now().Add(CleanAfter + time.Hour)
	past, recent := at.Add(-OrphanAfter-time.Hour), at.Add(-time.Minute)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(young, recent, recent); err != nil {
		t.Fatal(err)
	}
	r = e.h.Housekeep(ctx, at)
	if len(r.Worktrees) != 1 || r.Worktrees[0].Session != ts.Lead {
		t.Fatalf("lead on main: %+v", r)
	}
	if b := gitIn(t, repo, "branch", "--list", lead.Branch); b != "" {
		t.Errorf("the lead's branch was kept: %q", b)
	}
	if len(r.Orphans) != 1 || filepath.Base(r.Orphans[0]) != "old-orphan" {
		t.Errorf("orphans %+v", r.Orphans)
	}
	if _, err := os.Stat(young); err != nil {
		t.Error("the young orphan went")
	}
}

// The soft cap never takes a worktree that fell asleep minutes ago (it
// once walked past older worktrees holding work and removed the newest
// clean ones, a person's own conversations among them, a minute after
// they slept), nor the worktree of a conversation the person started.
func TestCapSparesYoungAndTopLevel(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, repo, false)
	lead, _ := e.m.Session(ts.Lead)
	wm, _ := e.m.Session(w.ID)
	// The worker's work committed and on main: safe to remove.
	gitIn(t, wm.Worktree, "add", "w.txt")
	gitIn(t, wm.Worktree, "commit", "-q", "-m", "work")
	gitIn(t, repo, "merge", "-q", "--ff-only", wm.Branch)
	if err := e.m.Stop(ctx, ts.Lead); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the lead stopped", 10*time.Second, func() bool {
		m, _ := e.m.Session(ts.Lead)
		return exited(m)
	})
	if x, _ := e.h.db.Session(ts.Lead); x.Parent != "" {
		t.Fatalf("the lead has a parent %q", x.Parent)
	}
	inactiveCap = 0
	defer func() { inactiveCap = InactiveCap }()
	r := e.h.Housekeep(ctx, time.Now().Add(time.Minute))
	if len(r.Worktrees) != 0 {
		t.Fatalf("the cap removed worktrees asleep for a minute: %+v", r.Worktrees)
	}
	for _, p := range []string{wm.Worktree, lead.Worktree} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s went: %v", p, err)
		}
	}
	if len(r.OverCap) != 1 {
		t.Errorf("over cap %+v", r.OverCap)
	}
	// Hours later (CapAfter, still short of CleanAfter) the cap does take
	// the teammate's safe worktree, and still not the lead's.
	r = e.h.Housekeep(ctx, time.Now().Add(CapAfter+time.Hour))
	if len(r.Worktrees) != 1 || r.Worktrees[0].Session != w.ID {
		t.Fatalf("the cap after %v removed %+v, want the worker only", CapAfter, r.Worktrees)
	}
	if _, err := os.Stat(wm.Worktree); !os.IsNotExist(err) {
		t.Errorf("the worker's worktree is left: %v", err)
	}
	if _, err := os.Stat(lead.Worktree); err != nil {
		t.Errorf("the lead's worktree went: %v", err)
	}
}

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
	if _, err := e.h.dlv.deliverFile(row, f, "out", "present"); err != nil {
		t.Fatal(err)
	}
	if e.h.unsavedDeliverables("s1", dir) {
		t.Fatal("a saved deliverable counted as unsaved")
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(f, later, later); err != nil {
		t.Fatal(err)
	}
	if !e.h.unsavedDeliverables("s1", dir) {
		t.Error("a changed deliverable counted as saved")
	}
	if e.h.unsavedDeliverables("s1", t.TempDir()) {
		t.Error("a deliverable elsewhere counted")
	}
}

// Read-only roles get plan mode and no worktree.
func TestReadOnlyRole(t *testing.T) {
	for _, c := range []struct {
		role, mode, want string
		ro               bool
	}{
		{"advisor", "", agentd.ModePlan, true},
		{"调研", agentd.ModeBypass, agentd.ModePlan, true},
		{"Research", "", agentd.ModePlan, true},
		{"worker", agentd.ModePlan, agentd.ModePlan, true},
		{"worker", agentd.ModeBypass, agentd.ModeBypass, false},
		{"backend", "", "", false},
	} {
		if mode, ro := readOnlyMode(c.role, c.mode); mode != c.want || ro != c.ro {
			t.Errorf("%q %q: %q %v", c.role, c.mode, mode, ro)
		}
	}
}
