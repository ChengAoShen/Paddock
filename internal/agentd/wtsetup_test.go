package agentd

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A project's setup command runs once in a new worktree, in it.
func TestWorktreeSetupRuns(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no sh")
	}
	m := newManager(t)
	repo := gitRepo(t)
	var asked string
	m.SetWorktreeSetup(func(r string) string { asked = r; return "echo ready > setup.txt" })
	meta, err := m.Create(context.Background(), CreateRequest{Agent: "fake", Dir: repo, Worktree: true})
	if err != nil {
		t.Fatal(err)
	}
	setupRuns.Wait()
	if asked == "" {
		t.Fatal("not asked for the project's command")
	}
	if b, err := os.ReadFile(filepath.Join(meta.Worktree, "setup.txt")); err != nil || string(b) != "ready\n" {
		t.Fatalf("setup output %q %v", b, err)
	}
}
