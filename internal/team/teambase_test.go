package team

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The start menu's branch: the lead's worktree branches from it, not from
// the repository's HEAD.
func TestCreateTeamBase(t *testing.T) {
	e := newEnv(t)
	dir := gitRepo(t)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("checkout", "-q", "-b", "feature")
	git("commit", "-q", "--allow-empty", "-m", "on feature")
	want := git("rev-parse", "HEAD")
	git("checkout", "-q", "main")
	if git("rev-parse", "HEAD") == want {
		t.Fatal("main is at feature's commit")
	}

	ts, err := e.h.CreateTeam(context.Background(), CreateTeamRequest{Dir: dir, Template: TemplateSingle, Lead: MemberSpec{Agent: "fake", Effort: "high"}, Base: "feature"})
	if err != nil {
		t.Fatal(err)
	}
	var wt string
	waitFor(t, "the lead's worktree", 30*time.Second, func() bool {
		m, err := e.m.Session(ts.Lead)
		wt = m.Worktree
		return err == nil && wt != ""
	})
	if m, err := e.m.Session(ts.Lead); err != nil || m.Effort != "high" {
		t.Errorf("the lead thinks at %q, want high (%v)", m.Effort, err)
	}
	cmd := exec.Command("git", "-C", wt, "rev-parse", "HEAD^{commit}")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != want {
		t.Fatalf("the lead's worktree is at %s, want feature's %s", got, want)
	}
}
