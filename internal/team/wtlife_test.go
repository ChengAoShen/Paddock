package team

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

func codes(c WorktreeCheck) []string {
	var out []string
	for _, b := range c.Blockers {
		out = append(out, b.Code)
	}
	return out
}

func checkOf(p WorktreePreview, session string) (WorktreeCheck, bool) {
	for _, c := range p.Worktrees {
		if c.Session == session {
			return c, true
		}
	}
	return WorktreeCheck{}, false
}

func ruleOf(runs []WorktreeRun, session string) string {
	for _, r := range runs {
		for _, c := range r.Removed {
			if c.Session == session {
				return c.Rule
			}
		}
	}
	return ""
}

// The rules' defaults: only the teammate-merged one is on; one left out
// of a change keeps its value.
func TestWorktreeRuleDefaults(t *testing.T) {
	var r *WorktreeRules
	for _, rule := range Rules {
		if r.On(rule) != (rule == RuleMemberMerged) {
			t.Errorf("%s default %v", rule, r.On(rule))
		}
	}
	on, off := true, false
	r = r.over(&WorktreeRules{Merged: &on})
	r = r.over(&WorktreeRules{MemberMerged: &off})
	if !r.On(RuleMerged) || r.On(RuleMemberMerged) || r.On(RuleInactive) {
		t.Errorf("over: %+v", r.resolved())
	}
}

// Each rule matches what it says, never within the quiet hour.
func TestMatchRules(t *testing.T) {
	now := time.Now()
	all := (&WorktreeRules{}).over(func() *WorktreeRules {
		v := true
		return &WorktreeRules{MemberMerged: &v, Merged: &v, Unchanged: &v, Inactive: &v}
	}())
	for _, c := range []struct {
		name                       string
		idle                       time.Duration
		member                     bool
		unmerged, changes, commits int
		want                       []string
	}{
		{"quiet hour", 30 * time.Minute, true, 0, 0, 0, nil},
		{"member merged", 2 * time.Hour, true, 0, 0, 3, []string{RuleMemberMerged, RuleMerged}},
		{"merged", 2 * time.Hour, false, 0, 0, 3, []string{RuleMerged}},
		{"unmerged", 2 * time.Hour, false, 2, 0, 3, nil},
		{"unknown", 2 * time.Hour, false, -1, 0, -1, nil},
		{"unchanged a day", 25 * time.Hour, false, 0, 0, 0, []string{RuleMerged, RuleUnchanged}},
		{"edited, a day", 25 * time.Hour, false, 1, 0, 1, nil},
		{"inactive", InactiveFor + time.Hour, false, 4, 1, 4, []string{RuleInactive}},
	} {
		chk := WorktreeCheck{LastActive: now.Add(-c.idle)}
		matchRules(&chk, all, now, c.member, c.unmerged, c.changes, c.commits)
		if !slices.Equal(chk.Matches, c.want) {
			t.Errorf("%s: %v, want %v", c.name, chk.Matches, c.want)
		}
	}
	// A state git cannot tell blocks.
	chk := WorktreeCheck{Path: t.TempDir()}
	lostIgnored(&chk)
	if !chk.blocked(BlockUnknown) {
		t.Errorf("not a repository: %+v", chk.Blockers)
	}
}

// The rules on a real team: the defaults take nothing that is not a
// merged teammate's; an opt-in rule takes what it matches once it is on;
// a blocker keeps it and the history says why; AutoClean off stops all.
func TestWorktreeRules(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, repo, false)
	lead, _ := e.m.Session(ts.Lead)
	wm, _ := e.m.Session(w.ID)
	now := time.Now()

	// Defaults: a month later the dirty worker (never auto-merged) stays.
	if r := e.h.Housekeep(ctx, now.Add(InactiveFor+time.Hour)); len(r.Worktrees) != 0 {
		t.Fatalf("defaults removed %+v", r.Worktrees)
	}
	var pv WorktreePreview
	e.get(t, "/v1/housekeeping/worktrees/preview", &pv)
	if !pv.AutoClean || !pv.Rules.On(RuleMemberMerged) || pv.Rules.On(RuleMerged) || pv.Rules.On(RuleUnchanged) || pv.Rules.On(RuleInactive) {
		t.Fatalf("preview defaults %+v %+v", pv, pv.Rules)
	}

	// Inactive on: matched, kept for its uncommitted file, and the run
	// says so.
	var got ReclaimSettings
	if code := e.putJSON(t, "/v1/reclaim", map[string]any{"rules": map[string]bool{RuleInactive: true}}, &got); code != 200 {
		t.Fatalf("put %d", code)
	}
	if !got.Rules.On(RuleInactive) || !got.Rules.On(RuleMemberMerged) || got.Rules.On(RuleMerged) {
		t.Fatalf("rules %+v", got.Rules.resolved())
	}
	r := e.h.Housekeep(ctx, now.Add(InactiveFor+time.Hour))
	if len(r.Worktrees) != 0 {
		t.Fatalf("removed a dirty worktree: %+v", r.Worktrees)
	}
	var hist struct{ Runs []WorktreeRun }
	e.get(t, "/v1/housekeeping/worktrees/history", &hist)
	kept := false
	for _, c := range hist.Runs[0].Blocked {
		kept = kept || (c.Session == w.ID && c.Rule == RuleInactive && slices.Contains(codes(c), BlockChanges))
	}
	if !kept {
		t.Fatalf("history %+v", hist.Runs)
	}

	// Clean, never committed: the unchanged rule takes it after a day,
	// only once it is on.
	if err := os.Remove(filepath.Join(wm.Worktree, "w.txt")); err != nil {
		t.Fatal(err)
	}
	if got := e.h.converge(ctx, now.Add(25*time.Hour)); len(got) != 0 {
		t.Fatalf("removed with the unchanged rule off: %+v", got)
	}
	e.putJSON(t, "/v1/reclaim", map[string]any{"rules": map[string]bool{RuleUnchanged: true}}, nil)
	if got := e.h.converge(ctx, now.Add(30*time.Minute)); len(got) != 0 {
		t.Fatalf("removed within the quiet hour: %+v", got)
	}
	if got := e.h.converge(ctx, now.Add(25*time.Hour)); len(got) != 1 || got[0].Session != w.ID {
		t.Fatalf("unchanged: %+v", got)
	}
	if b := gitIn(t, repo, "branch", "--list", wm.Branch); b != "" {
		t.Errorf("its branch was kept: %q", b)
	}
	e.get(t, "/v1/housekeeping/worktrees/history", &hist)
	if ruleOf(hist.Runs, w.ID) != RuleUnchanged {
		t.Errorf("history %+v", hist.Runs[0])
	}

	// The lead, stopped, its work on main: the merged rule takes it, not
	// while AutoClean is off.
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
	gitIn(t, lead.Worktree, "add", "l.txt")
	gitIn(t, lead.Worktree, "commit", "-q", "-m", "lead's work")
	gitIn(t, repo, "merge", "-q", "--ff-only", lead.Branch)
	at := time.Now().Add(2 * time.Hour)
	if r := e.h.Housekeep(ctx, at); len(r.Worktrees) != 0 {
		t.Fatalf("removed with the merged rule off: %+v", r.Worktrees)
	}
	e.putJSON(t, "/v1/reclaim", map[string]any{"auto_clean": false, "rules": map[string]bool{RuleMerged: true}}, nil)
	if r := e.h.Housekeep(ctx, at); len(r.Worktrees) != 0 {
		t.Fatalf("removed with auto-clean off: %+v", r.Worktrees)
	}
	e.putJSON(t, "/v1/reclaim", map[string]any{"auto_clean": true}, nil)
	if r := e.h.Housekeep(ctx, at); len(r.Worktrees) != 1 || r.Worktrees[0].Session != ts.Lead {
		t.Fatalf("merged: %+v", r)
	}
	if _, err := os.Stat(lead.Worktree); !os.IsNotExist(err) {
		t.Errorf("the lead's worktree is left: %v", err)
	}
}

// Every blocker keeps a worktree a rule matches, and is named.
func TestWorktreeBlockers(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, repo, false)
	lead, _ := e.m.Session(ts.Lead)
	wm, _ := e.m.Session(w.ID)
	// Merged and inactive on, a month on: every worktree meets a rule.
	e.putJSON(t, "/v1/reclaim", map[string]any{"rules": map[string]bool{RuleMerged: true, RuleInactive: true}}, nil)
	at := time.Now().Add(InactiveFor + 2*time.Hour)
	check := func(id string) WorktreeCheck {
		t.Helper()
		c, ok := checkOf(e.h.PreviewWorktrees(ctx, at), id)
		if !ok {
			t.Fatalf("%s not in the preview", id)
		}
		return c
	}
	has := func(what, code string) {
		t.Helper()
		if c := check(w.ID); !slices.Contains(codes(c), code) || c.Removable() {
			t.Fatalf("%s: %v", what, c.Blockers)
		}
	}

	has("uncommitted", BlockChanges)
	gitIn(t, wm.Worktree, "add", "w.txt")
	gitIn(t, wm.Worktree, "commit", "-q", "-m", "work")
	has("a commit on no base", BlockUnmerged)
	// The lead: its agent is up, and its member's worktree (kept) is left.
	if c := check(ts.Lead); !slices.Contains(codes(c), BlockRunning) || !slices.Contains(codes(c), BlockTeam) {
		t.Errorf("lead %v", c.Blockers)
	}
	gitIn(t, lead.Worktree, "merge", "-q", "--ff-only", wm.Branch)
	if c := check(w.ID); !c.Removable() || c.Rule != RuleMerged {
		t.Fatalf("merged and clean: %+v", c)
	}

	// A git-ignored .env only it has; a copy .worktreeinclude names is not.
	common := strings.TrimSpace(gitIn(t, repo, "rev-parse", "--git-common-dir"))
	if !filepath.IsAbs(common) {
		common = filepath.Join(repo, common)
	}
	f, err := os.OpenFile(filepath.Join(common, "info", "exclude"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("\n.env\n")
	f.Close()
	if err := os.WriteFile(filepath.Join(wm.Worktree, ".env"), []byte("KEY=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := check(w.ID)
	if !slices.Contains(codes(c), BlockIgnored) || !slices.Contains(c.Blockers[0].Files, ".env") {
		t.Fatalf(".env: %+v", c.Blockers)
	}
	if err := os.WriteFile(filepath.Join(repo, ".worktreeinclude"), []byte(".env\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := check(w.ID); !c.Removable() {
		t.Fatalf("an included copy kept it: %+v", c.Blockers)
	}

	// Pinned.
	var st WorktreeState
	if code := e.putJSON(t, "/v1/sessions/"+w.ID+"/worktree/pin", map[string]bool{"pinned": true}, &st); code != 200 || !st.Pinned {
		t.Fatalf("pin %d %+v", code, st)
	}
	has("pinned", BlockPinned)
	e.putJSON(t, "/v1/sessions/"+w.ID+"/worktree/pin", map[string]bool{"pinned": false}, nil)

	// A git lock.
	gitIn(t, repo, "worktree", "lock", "--reason", "busy", wm.Worktree)
	has("locked", BlockLocked)
	gitIn(t, repo, "worktree", "unlock", wm.Worktree)

	// An open terminal.
	if _, err := e.m.StartTerminal(ctx, w.ID, agentd.TermRequest{Kind: agentd.TermShell, Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	has("terminal", BlockTerminal)
	if r := e.h.Housekeep(ctx, at); len(r.Worktrees) != 0 {
		t.Fatalf("removed with a terminal open: %+v", r.Worktrees)
	}
	if err := e.m.KillTerminal(ctx, w.ID, "shell"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the terminal ended", 10*time.Second, func() bool { return check(w.ID).Removable() })

	// A deliverable in it changed since it was saved.
	out := filepath.Join(wm.Worktree, ".env")
	if _, err := e.h.dlv.deliverFile(store.Session{ID: w.ID, Team: ts.ID}, out, "env", "present"); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	os.Chtimes(out, later, later)
	has("deliverable", BlockDeliverables)

	// Another session works inside it.
	other, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: wm.Worktree})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.m.Stop(context.Background(), other.ID) })
	has("in use", BlockInUse)
	if r := e.h.Housekeep(ctx, at); len(r.Worktrees) != 0 {
		t.Fatalf("removed a blocked worktree: %+v", r.Worktrees)
	}
	if _, err := os.Stat(wm.Worktree); err != nil {
		t.Fatal(err)
	}
}

// Archive keeps the branch and the conversation; resuming makes the
// folder again from the branch. Delete is refused without confirm while
// the branch holds commits on no base, and then removes folder and branch.
func TestArchiveResumeDelete(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	_, w := delegatedTeam(t, e, repo, false)
	wm, _ := e.m.Session(w.ID)
	base := "/v1/sessions/" + w.ID + "/worktree"

	if code, body := e.postStatus(t, base+"/archive", map[string]any{}); code != 409 || !strings.Contains(body, "uncommitted") {
		t.Fatalf("archive dirty: %d %s", code, body)
	}
	gitIn(t, wm.Worktree, "add", "w.txt")
	gitIn(t, wm.Worktree, "commit", "-q", "-m", "work")
	if code, body := e.postStatus(t, base+"/archive", map[string]any{}); code != 200 {
		t.Fatalf("archive: %d %s", code, body)
	}
	var st WorktreeState
	e.get(t, base, &st)
	if st.Exists || !st.BranchExists || st.Unmerged != 1 {
		t.Fatalf("archived %+v", st)
	}
	if _, err := e.h.db.Session(w.ID); err != nil {
		t.Fatal("the conversation went")
	}

	// Resume: made again from its branch, its commit there.
	if _, err := e.m.Resume(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(wm.Worktree, "w.txt")); err != nil || string(b) != "work\n" {
		t.Fatalf("not rebuilt from the branch: %q %v", b, err)
	}
	e.idle(t, w.ID, 1)
	if err := e.m.Stop(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stopped", 10*time.Second, func() bool {
		m, _ := e.m.Session(w.ID)
		return exited(m)
	})

	// Delete: the commit is on no base.
	if code, body := e.postStatus(t, base+"/delete", map[string]any{}); code != 409 || !strings.Contains(body, "commits") {
		t.Fatalf("delete unmerged: %d %s", code, body)
	}
	if _, err := os.Stat(wm.Worktree); err != nil {
		t.Fatal("a refused delete removed the folder")
	}
	if code, body := e.postStatus(t, base+"/delete", map[string]bool{"confirm": true}); code != 200 {
		t.Fatalf("delete confirmed: %d %s", code, body)
	}
	if _, err := os.Stat(wm.Worktree); !os.IsNotExist(err) {
		t.Error("the folder is left")
	}
	if b := gitIn(t, repo, "branch", "--list", wm.Branch); b != "" {
		t.Errorf("the branch is left: %q", b)
	}
	if _, err := e.h.db.Session(w.ID); err != nil {
		t.Fatal("the conversation went")
	}
}

// Claude Code's worktrees: never by the default rule, never while locked
// or while a process works in one; an opt-in rule takes one otherwise.
func TestClaudeWorktrees(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: repo, Worktree: true}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(repo, ".claude", "worktrees", "agent-1")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "worktree-agent-1", path)
	real := realDir(path)
	at := time.Now().Add(2 * time.Hour)
	claude := func() (WorktreeCheck, bool) {
		for _, c := range e.h.PreviewWorktrees(ctx, at).Worktrees {
			if c.Kind == "claude" {
				return c, true
			}
		}
		return WorktreeCheck{}, false
	}
	if c, ok := claude(); !ok || c.Removable() || !slices.Contains(c.Matches, RuleMerged) {
		t.Fatalf("defaults: %+v %v", c, ok)
	}
	if r := e.h.Housekeep(ctx, at); len(r.Worktrees) != 0 {
		t.Fatalf("the default rule removed %+v", r.Worktrees)
	}
	e.putJSON(t, "/v1/reclaim", map[string]any{"rules": map[string]bool{RuleMerged: true}}, nil)

	gitIn(t, repo, "worktree", "lock", "--reason", "claude agent 7", path)
	if c, _ := claude(); c.Removable() || !slices.Contains(codes(c), BlockLocked) {
		t.Fatalf("locked: %+v", c)
	}
	if r := e.h.Housekeep(ctx, at); len(r.Worktrees) != 0 {
		t.Fatalf("removed a locked one: %+v", r.Worktrees)
	}
	gitIn(t, repo, "worktree", "unlock", path)

	sleep := exec.Command("sleep", "60")
	sleep.Dir = path
	if err := sleep.Start(); err != nil {
		t.Fatal(err)
	}
	if c, _ := claude(); c.Removable() || !slices.Contains(codes(c), BlockLocked) {
		_ = sleep.Process.Kill()
		t.Fatalf("a process inside: %+v", c)
	}
	_ = sleep.Process.Kill()
	_ = sleep.Wait()

	if r := e.h.Housekeep(ctx, at); len(r.Worktrees) != 1 || realDir(r.Worktrees[0].Path) != real {
		t.Fatalf("opt-in: %+v", r)
	}
	if b := gitIn(t, repo, "branch", "--list", "worktree-agent-1"); b != "" {
		t.Errorf("its branch is left: %q", b)
	}
}

// A worktree a rule took at the scan is not removed when it changed
// before the removal: the folder and its branch stay.
func TestRemoveRechecks(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	_, w := delegatedTeam(t, e, repo, false)
	wm, _ := e.m.Session(w.ID)
	if err := os.Remove(filepath.Join(wm.Worktree, "w.txt")); err != nil {
		t.Fatal(err)
	}
	e.putJSON(t, "/v1/reclaim", map[string]any{"rules": map[string]bool{RuleUnchanged: true}}, nil)
	at := time.Now().Add(25 * time.Hour)
	items, _, _, _, _ := e.h.scanWorktrees(ctx, at, e.h.reclaimSettings().Rules)
	var it *wtItem
	for _, x := range items {
		if x.Session == w.ID && x.Removable() {
			it = x
		}
	}
	if it == nil {
		t.Fatal("the rule did not take it")
	}
	// Meanwhile a file is written in it.
	if err := os.WriteFile(filepath.Join(wm.Worktree, "late.txt"), []byte("late\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.h.removeChecked(it); err == nil {
		t.Fatal("removed a worktree that changed after the scan")
	}
	if _, err := os.Stat(filepath.Join(wm.Worktree, "late.txt")); err != nil {
		t.Fatal(err)
	}
	if b := gitIn(t, repo, "branch", "--list", wm.Branch); b == "" {
		t.Error("its branch went")
	}
}

// Archive and delete do not pull a worktree from under another
// conversation: refused while it works there, asked about after.
func TestArchiveOtherConversation(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	_, w := delegatedTeam(t, e, repo, false)
	wm, _ := e.m.Session(w.ID)
	gitIn(t, wm.Worktree, "add", "w.txt")
	gitIn(t, wm.Worktree, "commit", "-q", "-m", "work")
	other, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: wm.Worktree})
	if err != nil {
		t.Fatal(err)
	}
	base := "/v1/sessions/" + w.ID + "/worktree"
	if code, body := e.postStatus(t, base+"/archive", map[string]bool{"confirm": true}); code != 409 || !strings.Contains(body, "another conversation") {
		t.Fatalf("archive under a working conversation: %d %s", code, body)
	}
	if code, body := e.postStatus(t, base+"/delete", map[string]bool{"confirm": true}); code != 409 {
		t.Fatalf("delete under a working conversation: %d %s", code, body)
	}
	if _, err := os.Stat(wm.Worktree); err != nil {
		t.Fatal("the folder went")
	}
	if err := e.m.Stop(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "stopped", 10*time.Second, func() bool {
		m, _ := e.m.Session(other.ID)
		return exited(m)
	})
	if code, body := e.postStatus(t, base+"/archive", map[string]any{}); code != 409 || !strings.Contains(body, "other conversation") {
		t.Fatalf("archive not asked about: %d %s", code, body)
	}
	if code, body := e.postStatus(t, base+"/archive", map[string]bool{"confirm": true}); code != 200 {
		t.Fatalf("archive confirmed: %d %s", code, body)
	}
}

// Delete never takes a branch other work is based on.
func TestBaseBranchKept(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ts, w := delegatedTeam(t, e, repo, false)
	lead, _ := e.m.Session(ts.Lead)
	wm, _ := e.m.Session(w.ID)
	x, _ := e.h.db.Session(w.ID)
	for _, b := range []string{lead.Branch, wm.RepoBranch} {
		if !e.h.baseBranch(x, wm, b) {
			t.Errorf("%s is not a base", b)
		}
	}
	if e.h.baseBranch(x, wm, wm.Branch) {
		t.Errorf("its own branch %s counted as a base", wm.Branch)
	}
}

// A pin by path holds whichever spelling of the path is used.
func TestPinPathSymlink(t *testing.T) {
	e := newEnv(t)
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if err := e.h.PinWorktree("", link, true); err != nil {
		t.Fatal(err)
	}
	if !e.h.pinned("", real) || !e.h.pinned("", link) {
		t.Fatal("the pin does not hold for the real path")
	}
}
