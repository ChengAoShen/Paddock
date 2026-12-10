package worktree

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

// Merging a member's branch into a lead's worktree: a clean merge makes a
// merge commit; a conflict is found first and leaves the lead's worktree
// as it was; a dirty lead is refused; the repository's main branch and
// the main checkout's branch are protected.
func TestMergeInto(t *testing.T) {
	repo := newRepo(t)
	lead, err := Create(CreateOptions{Repo: repo, Name: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	ok, _ := Create(CreateOptions{Repo: repo, Name: "ok"})
	clash, _ := Create(CreateOptions{Repo: repo, Name: "clash"})

	commit := func(dir, file, body string) {
		write(t, filepath.Join(dir, file), body)
		run(t, dir, "add", file)
		run(t, dir, "commit", "-q", "-m", file)
	}
	commit(ok.Path, "ok.txt", "ok\n")
	commit(lead.Path, "same.txt", "lead\n")
	commit(clash.Path, "same.txt", "member\n")

	if !Protected(repo, "main") || !Protected(repo, CurrentBranch(repo)) || Protected(repo, lead.Branch) {
		t.Errorf("protected: main %v, checkout %v, lead %v", Protected(repo, "main"), Protected(repo, CurrentBranch(repo)), Protected(repo, lead.Branch))
	}
	if n, err := Ahead(repo, lead.Branch, ok.Branch); err != nil || n != 1 {
		t.Errorf("ahead %d %v", n, err)
	}

	before := Head(lead.Path)
	files, err := MergeInto(lead.Path, lead.Branch, clash.Branch, "merge clash")
	if err != nil || !slices.Equal(files, []string{"same.txt"}) {
		t.Fatalf("conflict: %v %v", files, err)
	}
	if Head(lead.Path) != before {
		t.Error("a conflict moved the lead's branch")
	}
	if n, _ := Changes(lead.Path); n != 0 {
		t.Errorf("a conflict left %d changed files", n)
	}

	write(t, filepath.Join(lead.Path, "wip.txt"), "wip\n")
	if _, err := MergeInto(lead.Path, lead.Branch, ok.Branch, "m"); !errors.Is(err, ErrNotClean) {
		t.Errorf("dirty lead: %v", err)
	}
	run(t, lead.Path, "clean", "-fdq")

	if _, err := MergeInto(lead.Path, "other", ok.Branch, "m"); err == nil {
		t.Error("merged into a worktree on another branch")
	}
	if files, err := MergeInto(lead.Path, lead.Branch, ok.Branch, "merge ok"); err != nil || len(files) != 0 {
		t.Fatalf("clean merge: %v %v", files, err)
	}
	if n, _ := Ahead(repo, lead.Branch, ok.Branch); n != 0 {
		t.Error("the branch is not merged")
	}
	if Head(repo) == Head(lead.Path) {
		t.Error("main moved")
	}
}
