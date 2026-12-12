package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestPushAndFetchPaddockBranchGuards(t *testing.T) {
	root := t.TempDir()
	bare := filepath.Join(root, "remote.git")
	nodeRepo := filepath.Join(root, "node")
	hubRepo := filepath.Join(root, "hub")

	runGit(t, root, "init", "--bare", bare)
	runGit(t, root, "clone", bare, nodeRepo)
	if err := os.WriteFile(filepath.Join(nodeRepo, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, nodeRepo, "checkout", "-B", "main")
	runGit(t, nodeRepo, "add", "README.md")
	runGit(t, nodeRepo, "commit", "-m", "init")
	runGit(t, nodeRepo, "push", "-u", "origin", "main")

	runGit(t, root, "clone", bare, hubRepo)
	runGit(t, hubRepo, "checkout", "main")

	// Guard: refusing non-paddock or protected branches.
	if err := PushBranch(nodeRepo, "origin", "main"); err == nil {
		t.Fatal("expected PushBranch to refuse main")
	}
	if err := FetchBranch(hubRepo, "origin", "feature/user"); err == nil {
		t.Fatal("expected FetchBranch to refuse non-paddock branch")
	}

	// Valid paddock/* branch round-trips cleanly across separate clones.
	runGit(t, nodeRepo, "checkout", "-b", "paddock/worker-1")
	if err := os.WriteFile(filepath.Join(nodeRepo, "worker.txt"), []byte("from node\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, nodeRepo, "add", "worker.txt")
	runGit(t, nodeRepo, "commit", "-m", "worker change")

	if err := PushBranch(nodeRepo, "origin", "paddock/worker-1"); err != nil {
		t.Fatalf("PushBranch failed: %v", err)
	}
	if err := FetchBranch(hubRepo, "origin", "paddock/worker-1"); err != nil {
		t.Fatalf("FetchBranch failed: %v", err)
	}
	ahead, err := Ahead(hubRepo, "main", "paddock/worker-1")
	if err != nil || ahead != 1 {
		t.Fatalf("expected hubRepo to see 1 commit ahead on fetched paddock/worker-1, got ahead=%d err=%v", ahead, err)
	}
}
