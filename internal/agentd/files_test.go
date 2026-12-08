package agentd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/worktree"
)

func TestMatchFiles(t *testing.T) {
	all := []string{"README.md", "internal/auth/login.go", "web/login.tsx", "docs/plan.md", "internal/lang/ocean.go"}
	for q, want := range map[string]string{
		"":         "README.md internal/auth/login.go web/login.tsx docs/plan.md internal/lang/ocean.go",
		"int":      "internal/auth/login.go internal/lang/ocean.go web/login.tsx", // a prefix first, then its letters in order
		"login":    "internal/auth/login.go web/login.tsx",
		"ocean":    "internal/lang/ocean.go",
		"AUTH/lo":  "internal/auth/login.go",
		"ilgo":     "internal/auth/login.go internal/lang/ocean.go",
		"missing!": "",
	} {
		if got := strings.Join(matchFiles(all, q), " "); got != want {
			t.Errorf("matchFiles(%q) = %q, want %q", q, got, want)
		}
	}
}

func TestWorktreeFilesHonorGitignore(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Skipf("git: %v %s", err, out)
		}
	}
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".gitignore", "build/\n")
	write("main.go", "package main")
	write("build/out.bin", "x")
	write("pkg/new.go", "package pkg") // untracked, not ignored
	got, err := worktree.Files(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s := strings.Join(got, " "); s != ".gitignore main.go pkg/new.go" {
		t.Errorf("files = %q", s)
	}
}
