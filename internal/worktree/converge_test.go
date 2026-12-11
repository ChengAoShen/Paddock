package worktree

import (
	"os"
	"path/filepath"
	"testing"
)

// Commits tells an untouched branch (only its creation) from one with
// work, through the reflog.
func TestCommitsSinceCreated(t *testing.T) {
	repo := newRepo(t)
	empty, err := Create(CreateOptions{Repo: repo, Name: "empty"})
	if err != nil {
		t.Fatal(err)
	}
	busy, _ := Create(CreateOptions{Repo: repo, Name: "busy"})
	write(t, filepath.Join(busy.Path, "b.txt"), "b\n")
	run(t, busy.Path, "add", "b.txt")
	run(t, busy.Path, "commit", "-q", "-m", "work")
	if n, ok := Commits(repo, empty.Branch); !ok || n != 0 {
		t.Errorf("empty branch: %d %v", n, ok)
	}
	if n, ok := Commits(repo, busy.Branch); !ok || n != 1 {
		t.Errorf("busy branch: %d %v", n, ok)
	}
	if _, ok := Commits(repo, "paddock/none"); ok {
		t.Error("a missing branch: want unknown")
	}
}

// Remove with deleteBranch and DeleteBranch both drop the branch; deleting
// a branch that is gone is no error.
func TestRemoveDeletesBranch(t *testing.T) {
	repo := newRepo(t)
	w, err := Create(CreateOptions{Repo: repo, Name: "gone"})
	if err != nil {
		t.Fatal(err)
	}
	if err := Remove(repo, w.Path, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.Path); !os.IsNotExist(err) {
		t.Error("the folder is still there")
	}
	if out, _ := git(repo, nil, "branch", "--list", w.Branch); out != "" {
		t.Errorf("branch kept: %q", out)
	}
	if err := DeleteBranch(repo, w.Branch); err != nil {
		t.Errorf("deleting a gone branch: %v", err)
	}
	k, _ := Create(CreateOptions{Repo: repo, Name: "kept"})
	run(t, repo, "worktree", "remove", "--force", k.Path)
	if err := DeleteBranch(repo, k.Branch); err != nil {
		t.Fatal(err)
	}
	if out, _ := git(repo, nil, "branch", "--list", k.Branch); out != "" {
		t.Errorf("branch kept: %q", out)
	}
}

// Orphans finds folders in Paddock's worktrees folder that git does not
// know; RemoveOrphan deletes those and refuses a real worktree or a path
// elsewhere.
func TestOrphans(t *testing.T) {
	repo := newRepo(t)
	live, err := Create(CreateOptions{Repo: repo, Name: "live"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Create(CreateOptions{Repo: repo, Name: "lost"}); err != nil {
		t.Fatal(err)
	}
	// The worktree's record goes (as after a crash), its folder stays.
	if err := os.RemoveAll(filepath.Join(repo, ".git", "worktrees", "lost")); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(filepath.Dir(live.Path), "stray")
	write(t, filepath.Join(stray, "x.txt"), "x\n")
	if err := Prune(repo); err != nil {
		t.Fatal(err)
	}
	got, err := Orphans(repo, "")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, o := range got {
		names[filepath.Base(o.Path)] = true
		if o.Modified.IsZero() {
			t.Errorf("%s: no time", o.Path)
		}
	}
	if len(got) != 2 || !names["lost"] || !names["stray"] {
		t.Fatalf("orphans %+v", got)
	}
	if err := RemoveOrphan(repo, "", live.Path); err == nil {
		t.Error("removed a registered worktree")
	}
	if err := RemoveOrphan(repo, "", t.TempDir()); err == nil {
		t.Error("removed a folder elsewhere")
	}
	for _, o := range got {
		if err := RemoveOrphan(repo, "", o.Path); err != nil {
			t.Fatal(err)
		}
	}
	if left, _ := Orphans(repo, ""); len(left) != 0 {
		t.Errorf("left %+v", left)
	}
	if _, err := os.Stat(live.Path); err != nil {
		t.Error("the live worktree went")
	}
}
