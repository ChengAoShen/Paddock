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
	if r, ok := m.LastSetup(repo); !ok || !r.OK || r.Running || r.Session != meta.ID || r.Command != "echo ready > setup.txt" {
		t.Fatalf("last run %+v %v", r, ok)
	}
	m.SetWorktreeSetup(func(string) string { return "echo broken; exit 3" })
	if _, err := m.Create(context.Background(), CreateRequest{Agent: "fake", Dir: repo, Worktree: true}); err != nil {
		t.Fatal(err)
	}
	setupRuns.Wait()
	if r, _ := m.LastSetup(repo); r.OK || r.Output != "broken\n" || r.Error == "" {
		t.Fatalf("failed run %+v", r)
	}
}
