package team

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/worktree"
)

// One task to several agents: each version in its own worktree on its
// own branch named after the task; keeping one merges its branch into the
// lead's and archives the others' folders, keeping their branches; a
// version with uncommitted work is not archived.
func TestVersionsKeepArchivesOthers(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	say := acptest.Script(acptest.Step{Write: "v.txt", Content: "version\n"})
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Dark mode", Description: say, Dir: repo, Template: TemplateVersions,
		Lead: MemberSpec{Agent: "fake"}, Workers: []MemberSpec{{Agent: "fake", Name: "alpha"}, {Agent: "fake2", Name: "beta"}}, AutoApprove: true}, &ts)
	var a, b string
	for _, m := range ts.Members {
		switch m.Name {
		case "alpha":
			a = m.ID
		case "beta":
			b = m.ID
		}
	}
	if a == "" || b == "" {
		t.Fatalf("members %+v", ts.Members)
	}
	for _, id := range []string{ts.Lead, a, b} {
		e.idle(t, id, 1)
	}
	lm, _ := e.m.Session(ts.Lead)
	am, _ := e.m.Session(a)
	bm, _ := e.m.Session(b)
	if am.Worktree == bm.Worktree || am.Branch == bm.Branch || !strings.HasPrefix(am.Branch, "paddock/alpha-") {
		t.Fatalf("versions share a place or are badly named: %s %s / %s %s", am.Worktree, am.Branch, bm.Worktree, bm.Branch)
	}

	var st VersionsState
	e.get(t, "/v1/teams/"+ts.ID+"/versions", &st)
	if len(st.Versions) != 2 || st.LeadBranch != lm.Branch || st.Versions[0].Changes != 1 || !st.Versions[0].Exists {
		t.Fatalf("versions %+v", st)
	}

	// The lead ran the task too: its worktree is dirty, so nothing merges.
	if code, body := e.postStatus(t, "/v1/teams/"+ts.ID+"/versions/keep", map[string]string{"session": a}); code != 409 || !strings.Contains(body, "uncommitted") {
		t.Fatalf("dirty lead: %d %s", code, body)
	}
	// Refused means untouched: alpha's work is still uncommitted.
	if n, _ := worktree.Changes(am.Worktree); n != 1 {
		t.Fatalf("a refused keep committed the version's work: %d changes left", n)
	}
	gitIn(t, lm.Worktree, "clean", "-fdq")

	// beta's work is uncommitted: kept, not archived.
	var res KeepResult
	e.post(t, "/v1/teams/"+ts.ID+"/versions/keep", map[string]string{"session": a}, &res)
	if !res.Merged || len(res.Archived) != 0 || res.Left[b] == "" {
		t.Fatalf("keep: %+v", res)
	}
	if got, err := os.ReadFile(filepath.Join(lm.Worktree, "v.txt")); err != nil || string(got) != "version\n" {
		t.Fatalf("not merged into the lead: %q %v", got, err)
	}
	if _, err := os.Stat(bm.Worktree); err != nil {
		t.Fatal("a version with uncommitted work was archived")
	}

	// Committed, beta goes: folder archived, branch kept.
	gitIn(t, bm.Worktree, "add", "v.txt")
	gitIn(t, bm.Worktree, "commit", "-q", "-m", "beta")
	res = KeepResult{}
	e.post(t, "/v1/teams/"+ts.ID+"/versions/keep", map[string]string{"session": a}, &res)
	if res.Merged || len(res.Archived) != 1 || res.Archived[0] != b {
		t.Fatalf("keep again: %+v", res)
	}
	if _, err := os.Stat(bm.Worktree); !os.IsNotExist(err) {
		t.Fatal("the other version's folder is left")
	}
	if !worktree.BranchExists(repo, bm.Branch) {
		t.Fatal("archiving took the other version's branch")
	}
	e.get(t, "/v1/teams/"+ts.ID+"/versions", &st)
	if st.Kept != a || !st.Versions[0].Kept || st.Versions[1].Exists {
		t.Fatalf("after keep %+v", st)
	}
	if rec := e.h.mergeRecord(a); rec == nil || rec.State != MergeMerged {
		t.Fatalf("no merge record: %+v", rec)
	}
}

// Keeping is only for a versions team's versions.
func TestKeepVersionRefusesOthers(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ts, w := delegatedTeam(t, e, repo, false)
	if code, _ := e.postStatus(t, "/v1/teams/"+ts.ID+"/versions/keep", map[string]string{"session": w.ID}); code != 400 {
		t.Fatalf("lead+workers team: %d", code)
	}
}
