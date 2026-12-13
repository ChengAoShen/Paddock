package worktree

import (
	"os"
	"path/filepath"
	"testing"
)

// A removed session worktree comes back at the same path: on its branch
// when the branch is left (a folder deleted by hand, too), from its latest
// checkpoint when the branch went with it, from the project's branch when
// there is no checkpoint, and not at all when nothing is left.
func TestRecreate(t *testing.T) {
	repo := newRepo(t)
	w, err := Create(CreateOptions{Repo: repo, Name: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w.Path, "b.txt"), "b\n")
	run(t, w.Path, "add", "b.txt")
	run(t, w.Path, "commit", "-q", "-m", "b")

	// The folder deleted by hand, the branch left.
	if err := os.RemoveAll(w.Path); err != nil {
		t.Fatal(err)
	}
	from, err := Recreate(repo, w.Path, w.Branch, "s1", "main")
	if err != nil || from != w.Branch || read(t, filepath.Join(w.Path, "b.txt")) != "b\n" {
		t.Fatalf("on its branch: from %q err %v", from, err)
	}

	// A checkpoint with an uncommitted file, then worktree and branch gone.
	write(t, filepath.Join(w.Path, "c.txt"), "c\n")
	if _, _, err := Snapshot(w.Path, "s1", "before turn"); err != nil {
		t.Fatal(err)
	}
	if err := Remove(repo, w.Path, true); err != nil {
		t.Fatal(err)
	}
	from, err = Recreate(repo, w.Path, w.Branch, "s1", "main")
	if err != nil || from != RefPrefix+"s1/1" || read(t, filepath.Join(w.Path, "c.txt")) != "c\n" {
		t.Fatalf("from its checkpoint: from %q err %v", from, err)
	}
	if b := run(t, w.Path, "rev-parse", "--abbrev-ref", "HEAD"); b != w.Branch {
		t.Errorf("on %q, want %q", b, w.Branch)
	}

	// No checkpoint: from the project's branch.
	if err := Remove(repo, w.Path, true); err != nil {
		t.Fatal(err)
	}
	from, err = Recreate(repo, w.Path, w.Branch, "other", "main")
	if err != nil || from != "main" || read(t, filepath.Join(w.Path, "a.txt")) != "a1\n" {
		t.Fatalf("from main: from %q err %v", from, err)
	}

	// Nothing to make it from.
	if err := Remove(repo, w.Path, true); err != nil {
		t.Fatal(err)
	}
	if _, err := Recreate(repo, w.Path, w.Branch, "other", ""); err == nil {
		t.Error("made again from nothing")
	}
	if _, err := os.Stat(w.Path); !os.IsNotExist(err) {
		t.Error("a folder was left")
	}
}
