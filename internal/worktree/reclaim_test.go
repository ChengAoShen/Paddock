package worktree

import (
	"os"
	"path/filepath"
	"testing"
)

// The clean action's classification on a real repository: a clean and
// merged worktree is safe; one with an uncommitted file or a commit the
// base lacks is not, and says why.
func TestInspectClassifies(t *testing.T) {
	repo := newRepo(t)
	clean, err := Create(CreateOptions{Repo: repo, Name: "clean"})
	if err != nil {
		t.Fatal(err)
	}
	dirty, _ := Create(CreateOptions{Repo: repo, Name: "dirty"})
	ahead, _ := Create(CreateOptions{Repo: repo, Name: "ahead"})
	merged, _ := Create(CreateOptions{Repo: repo, Name: "merged"})

	write(t, filepath.Join(dirty.Path, "new.txt"), "x\n")
	write(t, filepath.Join(dirty.Path, "ignored.log"), "ignored\n")
	write(t, filepath.Join(dirty.Path, DirName, "inbox", "1-a.png"), "paddock's own\n")
	for i, f := range []string{"b.txt", "c.txt", "d.txt"} {
		write(t, filepath.Join(ahead.Path, f), f)
		run(t, ahead.Path, "add", f)
		run(t, ahead.Path, "commit", "-q", "-m", "work "+string(rune('1'+i)))
	}
	write(t, filepath.Join(merged.Path, "m.txt"), "m\n")
	run(t, merged.Path, "add", "m.txt")
	run(t, merged.Path, "commit", "-q", "-m", "merged work")
	run(t, repo, "merge", "-q", "--no-edit", merged.Branch)

	cases := []struct {
		w                 Worktree
		changes, unmerged int
	}{
		{clean, 0, 0}, {dirty, 1, 0}, {ahead, 0, 3}, {merged, 0, 0},
	}
	for _, c := range cases {
		in, err := Inspect(c.w.Path, []string{"main"}, nil)
		if err != nil {
			t.Fatalf("%s: %v", c.w.Branch, err)
		}
		if in.Changes != c.changes || in.Unmerged != c.unmerged || in.Branch != c.w.Branch {
			t.Errorf("%s: %+v, want %d changes and %d unmerged", c.w.Branch, in, c.changes, c.unmerged)
		}
		if in.Safe() != (c.changes == 0 && c.unmerged == 0) {
			t.Errorf("%s: safe %v", c.w.Branch, in.Safe())
		}
	}
	// A base that does not exist is skipped; with none left it refuses to
	// call anything merged.
	if in, err := Inspect(ahead.Path, []string{"gone", "main"}, nil); err != nil || in.Unmerged != 3 {
		t.Errorf("with a missing base: %+v %v", in, err)
	}
	if _, err := Inspect(clean.Path, []string{"gone"}, nil); err == nil {
		t.Error("no base: want an error")
	}
}

// A worktree branched from a parent's checkpoint (as delegate does) that
// did nothing has no commits of its own to lose.
func TestInspectFromCheckpoint(t *testing.T) {
	repo := newRepo(t)
	write(t, filepath.Join(repo, "wip.txt"), "lead's uncommitted work\n")
	cp, _, err := Snapshot(repo, "lead1", "delegate")
	if err != nil {
		t.Fatal(err)
	}
	w, err := Create(CreateOptions{Repo: repo, Name: "worker", Base: cp.Commit})
	if err != nil {
		t.Fatal(err)
	}
	if in, _ := Inspect(w.Path, []string{"main"}, nil); in.Unmerged != 1 {
		t.Fatalf("without the parent's checkpoints the snapshot counts: %+v", in)
	}
	if in, err := Inspect(w.Path, []string{"main"}, []string{"lead1"}); err != nil || !in.Safe() {
		t.Fatalf("from the parent's checkpoint: %+v %v", in, err)
	}
}

// Owned accepts only a registered worktree inside Paddock's folder: never
// the main checkout, a folder elsewhere, or an unregistered folder there.
func TestOwnedRefusesOthers(t *testing.T) {
	repo := newRepo(t)
	w, err := Create(CreateOptions{Repo: repo, Name: "task"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Owned(repo, w.Path, ""); err != nil || got.Branch != w.Branch {
		t.Fatalf("own worktree: %+v %v", got, err)
	}
	// A worktree of the same repository outside .paddock/worktrees.
	outside := filepath.Join(t.TempDir(), "elsewhere")
	run(t, repo, "worktree", "add", "-q", "-b", "other", outside)
	stray := filepath.Join(repo, DirName, "worktrees", "stray")
	if err := os.MkdirAll(stray, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{repo, outside, stray, filepath.Join(repo, DirName, "worktrees"), filepath.Join(w.Path, "..", "..", "..")} {
		if _, err := Owned(repo, p, ""); err == nil {
			t.Errorf("%s: accepted", p)
		}
	}
	// The worktrees folder given explicitly (agentd's WorktreeDir).
	dir := t.TempDir()
	x, err := Create(CreateOptions{Repo: repo, Name: "x", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Owned(repo, x.Path, dir); err != nil {
		t.Errorf("in the given folder: %v", err)
	}
	if _, err := Owned(repo, x.Path, ""); err == nil {
		t.Error("outside the default folder: accepted")
	}
}
