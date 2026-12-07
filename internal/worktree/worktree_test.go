package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), identity...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	write(t, filepath.Join(dir, "a.txt"), "a1\n")
	write(t, filepath.Join(dir, ".gitignore"), "*.log\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-q", "-m", "init")
	return dir
}

func TestWorktreeLifecycle(t *testing.T) {
	repo := newRepo(t)
	w, err := Create(CreateOptions{Repo: repo, Name: "task1"})
	if err != nil {
		t.Fatal(err)
	}
	if w.Branch != "paddock/task1" || read(t, filepath.Join(w.Path, "a.txt")) != "a1\n" {
		t.Fatalf("worktree %+v", w)
	}
	if st := run(t, repo, "status", "--porcelain"); st != "" {
		t.Errorf("main repo dirty after create: %q", st)
	}
	list, err := List(repo)
	if err != nil || len(list) != 2 || !list[1].Paddock || list[1].Branch != "paddock/task1" {
		t.Fatalf("list %+v %v", list, err)
	}
	if _, err := Create(CreateOptions{Repo: repo, Name: "../bad"}); err == nil {
		t.Error("bad name accepted")
	}
	write(t, filepath.Join(w.Path, "new.txt"), "x")
	if err := Remove(repo, w.Path, true); err != nil {
		t.Fatal(err)
	}
	if list, _ := List(repo); len(list) != 1 {
		t.Errorf("still listed: %+v", list)
	}
	if out := run(t, repo, "branch", "--list", "paddock/task1"); out != "" {
		t.Errorf("branch kept: %q", out)
	}
}

func TestCheckpoints(t *testing.T) {
	repo := newRepo(t)
	head := run(t, repo, "rev-parse", "HEAD")
	// Stage something so we can see the user's index is untouched.
	write(t, filepath.Join(repo, "staged.txt"), "s\n")
	run(t, repo, "add", "staged.txt")
	indexBefore := run(t, repo, "diff", "--cached", "--name-only")

	c1, created, err := Snapshot(repo, "s1", "")
	if err != nil || !created || c1.N != 1 {
		t.Fatalf("snapshot 1: %+v %v %v", c1, created, err)
	}
	if again, created, _ := Snapshot(repo, "s1", ""); created || again.N != 1 {
		t.Errorf("unchanged tree made a new checkpoint: %+v", again)
	}

	// The agent edits, adds and deletes files; a log file is ignored.
	write(t, filepath.Join(repo, "a.txt"), "a2\n")
	write(t, filepath.Join(repo, "dir", "b.txt"), "b\n")
	write(t, filepath.Join(repo, "debug.log"), "noise\n")
	os.Remove(filepath.Join(repo, "staged.txt"))
	c2, created, err := Snapshot(repo, "s1", "turn 2")
	if err != nil || !created || c2.N != 2 || c2.Message != "turn 2" {
		t.Fatalf("snapshot 2: %+v %v", c2, err)
	}

	if run(t, repo, "rev-parse", "HEAD") != head {
		t.Error("HEAD moved")
	}
	if got := run(t, repo, "diff", "--cached", "--name-only"); got != indexBefore {
		t.Errorf("index changed: %q -> %q", indexBefore, got)
	}
	if p := run(t, repo, "rev-parse", c2.Commit+"^"); p != head {
		t.Errorf("checkpoint parent %s, want HEAD %s", p, head)
	}

	diff, err := Diff(repo, "s1", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"-a1", "+a2", "dir/b.txt", "staged.txt"} {
		if !strings.Contains(diff, want) {
			t.Errorf("diff lacks %q:\n%s", want, diff)
		}
	}
	if strings.Contains(diff, "debug.log") {
		t.Error("ignored file in diff")
	}

	backup, err := Restore(repo, "s1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if backup.N != 2 { // tree equals c2, so c2 is the backup
		t.Errorf("backup %+v", backup)
	}
	if read(t, filepath.Join(repo, "a.txt")) != "a1\n" || read(t, filepath.Join(repo, "staged.txt")) != "s\n" {
		t.Error("files not restored")
	}
	if _, err := os.Stat(filepath.Join(repo, "dir")); !os.IsNotExist(err) {
		t.Error("file created after the checkpoint survived the restore")
	}
	if read(t, filepath.Join(repo, "debug.log")) != "noise\n" {
		t.Error("ignored file touched")
	}
	if run(t, repo, "rev-parse", "HEAD") != head {
		t.Error("HEAD moved by restore")
	}

	// And back again.
	if _, err := Restore(repo, "s1", 2); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(repo, "dir", "b.txt")) != "b\n" || read(t, filepath.Join(repo, "a.txt")) != "a2\n" {
		t.Error("restore to 2 failed")
	}

	list, _ := Checkpoints(repo, "s1")
	if len(list) < 2 {
		t.Fatalf("checkpoints %+v", list)
	}
	if err := Delete(repo, "s1"); err != nil {
		t.Fatal(err)
	}
	if list, _ := Checkpoints(repo, "s1"); len(list) != 0 {
		t.Errorf("not deleted: %+v", list)
	}
}

func TestSnapshotEmptyRepoAndWorktree(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q")
	write(t, filepath.Join(dir, "x.txt"), "x")
	c, _, err := Snapshot(dir, "e", "")
	if err != nil {
		t.Fatal(err)
	}
	if out := run(t, dir, "show", c.Commit+":x.txt"); out != "x" {
		t.Errorf("content %q", out)
	}

	repo := newRepo(t)
	w, err := Create(CreateOptions{Repo: repo, Name: "wt"})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w.Path, "w.txt"), "w")
	c, _, err = Snapshot(w.Path, "wt", "")
	if err != nil {
		t.Fatal(err)
	}
	// Checkpoint refs are shared repository-wide.
	if out := run(t, repo, "show", c.Commit+":w.txt"); out != "w" {
		t.Errorf("content %q", out)
	}
	if st := run(t, w.Path, "status", "--porcelain"); st != "?? w.txt" {
		t.Errorf("worktree status %q", st)
	}
}

func TestCurrentBranch(t *testing.T) {
	repo := newRepo(t)
	b := CurrentBranch(repo)
	if b == "" {
		t.Fatal("no branch on a fresh repository")
	}
	w, err := Create(CreateOptions{Repo: repo, Name: "cb"})
	if err != nil {
		t.Fatal(err)
	}
	if got := CurrentBranch(w.Path); got != w.Branch || CurrentBranch(repo) != b {
		t.Fatalf("worktree on %q (want %q), checkout on %q (want %q)", got, w.Branch, CurrentBranch(repo), b)
	}
	if CurrentBranch(t.TempDir()) != "" {
		t.Fatal("a branch outside any repository")
	}
}
