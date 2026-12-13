package worktree

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A new worktree gets the git-ignored files .worktreeinclude names from
// the main checkout (not the ignored ones it does not name, nor tracked
// ones), and so does one made again after it was archived.
func TestWorktreeIncludeCopy(t *testing.T) {
	repo := newRepo(t)
	write(t, filepath.Join(repo, ".gitignore"), "*.log\n.env\nsecrets/\n")
	write(t, filepath.Join(repo, IncludeFile), ".env\nsecrets/\n")
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-q", "-m", "ignore")
	write(t, filepath.Join(repo, ".env"), "KEY=1\n")
	write(t, filepath.Join(repo, "secrets", "token"), "t\n")
	write(t, filepath.Join(repo, "debug.log"), "noise\n")

	w, err := Create(CreateOptions{Repo: repo, Name: "inc"})
	if err != nil {
		t.Fatal(err)
	}
	if w.Copied != 2 || read(t, filepath.Join(w.Path, ".env")) != "KEY=1\n" || read(t, filepath.Join(w.Path, "secrets", "token")) != "t\n" {
		t.Fatalf("copied %d: .env %q token %q", w.Copied, read(t, filepath.Join(w.Path, ".env")), read(t, filepath.Join(w.Path, "secrets", "token")))
	}
	if _, err := os.Stat(filepath.Join(w.Path, "debug.log")); !os.IsNotExist(err) {
		t.Error("an ignored file .worktreeinclude does not name was copied")
	}
	// The copies are not work removing it would lose.
	if lost, err := LostIgnored(w.Path); err != nil || len(lost) != 0 {
		t.Errorf("copies counted as lost: %v %v", lost, err)
	}

	// Archived (folder gone, branch kept) and made again: copied again.
	if err := Remove(repo, w.Path, false); err != nil {
		t.Fatal(err)
	}
	if _, err := Recreate(repo, w.Path, w.Branch, "inc", "main"); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(w.Path, ".env")) != "KEY=1\n" {
		t.Error("not copied into the worktree made again")
	}
}

// LostIgnored names the ignored files only the worktree has, and leaves
// out what a build makes again.
func TestLostIgnored(t *testing.T) {
	repo := newRepo(t)
	write(t, filepath.Join(repo, ".gitignore"), "*.log\n.env\nnode_modules/\nnotes/\n")
	run(t, repo, "add", ".")
	run(t, repo, "commit", "-q", "-m", "ignore")
	w, err := Create(CreateOptions{Repo: repo, Name: "lost"})
	if err != nil {
		t.Fatal(err)
	}
	if lost, _ := LostIgnored(w.Path); len(lost) != 0 {
		t.Fatalf("a fresh worktree loses %v", lost)
	}
	write(t, filepath.Join(w.Path, "node_modules", "x", "index.js"), "x\n")
	write(t, filepath.Join(w.Path, "run.log"), "x\n")
	if lost, _ := LostIgnored(w.Path); len(lost) != 0 {
		t.Fatalf("regenerable files counted: %v", lost)
	}
	write(t, filepath.Join(w.Path, ".env"), "KEY=2\n")
	write(t, filepath.Join(w.Path, "notes", "a.md"), "n\n")
	lost, err := LostIgnored(w.Path)
	if err != nil || !slices.Equal(lost, []string{".env", "notes/"}) {
		t.Fatalf("lost %v %v", lost, err)
	}
}

// Claude Code's worktrees are found by place and branch; their git lock
// is read; the processes working inside one are found.
func TestClaudeWorktreesAndLocks(t *testing.T) {
	repo := newRepo(t)
	path := filepath.Join(repo, ".claude", "worktrees", "agent-1")
	run(t, repo, "worktree", "add", "-q", "-b", "worktree-agent-1", path)
	other := filepath.Join(t.TempDir(), "x")
	run(t, repo, "worktree", "add", "-q", "-b", "worktree-elsewhere", other)
	list, err := ClaudeWorktrees(repo)
	if err != nil || len(list) != 1 || realPath(list[0].Path) != realPath(path) || list[0].Locked {
		t.Fatalf("claude worktrees %+v %v", list, err)
	}
	if _, err := ClaudeOwned(repo, other); err == nil {
		t.Error("a worktree elsewhere counted as Claude Code's")
	}
	run(t, repo, "worktree", "lock", "--reason", "claude agent 42", path)
	list, _ = ClaudeWorktrees(repo)
	if !list[0].Locked || list[0].LockReason != "claude agent 42" {
		t.Fatalf("lock not read: %+v", list[0])
	}

	old := processCwds
	defer func() { processCwds = old }()
	processCwds = func() (map[int]string, error) {
		return map[int]string{os.Getpid(): path, 4242: filepath.Join(path, "sub"), 4343: repo}, nil
	}
	if pids, err := ProcessesIn(path); err != nil || !slices.Equal(pids, []int{4242}) {
		t.Errorf("processes %v %v", pids, err)
	}
}

// BranchUnmerged counts a branch's commits on none of the bases.
func TestBranchUnmerged(t *testing.T) {
	repo := newRepo(t)
	w, err := Create(CreateOptions{Repo: repo, Name: "um"})
	if err != nil {
		t.Fatal(err)
	}
	if n, ok := BranchUnmerged(repo, w.Branch, []string{"main"}, nil); !ok || n != 0 {
		t.Fatalf("fresh %d %v", n, ok)
	}
	write(t, filepath.Join(w.Path, "b.txt"), "b\n")
	run(t, w.Path, "add", "b.txt")
	run(t, w.Path, "commit", "-q", "-m", "b")
	if n, ok := BranchUnmerged(repo, w.Branch, []string{"main", "nope"}, nil); !ok || n != 1 {
		t.Fatalf("one commit %d %v", n, ok)
	}
	if _, ok := BranchUnmerged(repo, w.Branch, []string{"nope"}, nil); ok {
		t.Error("compared with nothing")
	}
	if HeadTime(w.Path).IsZero() {
		t.Error("no head time")
	}
}
