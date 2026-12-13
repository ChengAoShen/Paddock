package agentd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"paddock/internal/worktree"
)

func TestStartFailureWording(t *testing.T) {
	notFound := fmt.Errorf("start agy: %w", &exec.Error{Name: "agy", Err: exec.ErrNotFound})
	for _, c := range []struct {
		name   string
		err    error
		code   int
		stderr string
		want   []string
	}{
		{"program missing", notFound, 0, "", []string{"Antigravity CLI is not installed", "agy was not found", "install: brew x"}},
		{"exit 127", nil, 127, "sh: agy: command not found", []string{"Antigravity CLI refused to start"}},
		{"refused", nil, 1, "error: Not logged in", []string{"Antigravity CLI refused to start: error: Not logged in"}},
		{"refused silently", nil, 2, "", []string{"refused to start: it exited with status 2 and said nothing"}},
		{"cannot run", errors.New("start agy: fork/exec /x/agy: permission denied"), 0, "", []string{"refused to start: fork/exec /x/agy: permission denied"}},
	} {
		got := startFailure("Antigravity CLI", "agy", "brew x", c.err, c.code, c.stderr).Error()
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q lacks %q", c.name, got, w)
			}
		}
	}
	if got := startFailure("X", "x", "", nil, 127, "").Error(); strings.Contains(got, "install:") {
		t.Errorf("no install hint expected: %q", got)
	}
}

func TestLastLines(t *testing.T) {
	if got := lastLines("a\n\n b \nc\nd\n", 2); got != "c / d" {
		t.Errorf("got %q", got)
	}
}

// A session whose program is missing, or ends at once with a message, ends
// in error with a plain message.
func TestSessionStartFailureMessage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	for _, c := range []struct {
		name  string
		agent Agent
		want  string
	}{
		{"missing", Agent{ID: "gone", Name: "Gone", Command: "/nonexistent/gone-agent"}, "Gone is not installed"},
		{"exit 127", Agent{ID: "e127", Name: "E127", Command: "sh", Args: []string{"-c", "echo 'sh: x: not found' >&2; exit 127"}}, "E127 refused to start: sh: x: not found"},
		{"refuses", Agent{ID: "nope", Name: "Nope", Command: "sh", Args: []string{"-c", "echo 'please sign in' >&2; exit 1"}}, "Nope refused to start: please sign in"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newManager(t)
			m.reg.Add(c.agent)
			meta, err := m.Create(context.Background(), CreateRequest{Agent: c.agent.ID, Dir: t.TempDir(), Direct: true})
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(10 * time.Second)
			for time.Now().Before(deadline) {
				if s, err := m.Session(meta.ID); err == nil && (s.Status == StatusError || s.Status == StatusExited) {
					if !strings.Contains(s.Error, c.want) {
						t.Fatalf("status %s, error %q; want it to contain %q", s.Status, s.Error, c.want)
					}
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Fatal("session never failed")
		})
	}
}

func TestResumeRemovedWorktree(t *testing.T) {
	m := newManager(t)
	dir := filepath.Join(t.TempDir(), "removed")
	meta := Meta{ID: "removed", Dir: dir, Worktree: dir}
	if err := m.store.Save(meta); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Resume(context.Background(), meta.ID); err == nil || !strings.Contains(err.Error(), "start a new teammate") {
		t.Fatalf("Resume error = %v", err)
	}
}

// A session whose worktree housekeeping removed gets it back on resume, at
// the same path and on its branch.
func TestResumeRecreatesRemovedWorktree(t *testing.T) {
	repo := gitRepo(t)
	w, err := worktree.Create(worktree.CreateOptions{Repo: repo, Name: "gone"})
	if err != nil {
		t.Fatal(err)
	}
	meta := Meta{ID: "gone", Dir: w.Path, Worktree: w.Path, Repo: repo, Branch: w.Branch, RepoBranch: "main"}
	if err := worktree.Remove(repo, w.Path, true); err != nil {
		t.Fatal(err)
	}
	if err := CheckSessionDir(meta); err != nil {
		t.Fatalf("CheckSessionDir: %v", err)
	}
	if b := worktree.CurrentBranch(w.Path); b != w.Branch {
		t.Errorf("recreated on %q, want %q", b, w.Branch)
	}
}

// Another node's session is not made again on this machine.
func TestCheckSessionDirLeavesOtherNodes(t *testing.T) {
	repo := gitRepo(t)
	w, err := worktree.Create(worktree.CreateOptions{Repo: repo, Name: "far"})
	if err != nil {
		t.Fatal(err)
	}
	if err := worktree.Remove(repo, w.Path, true); err != nil {
		t.Fatal(err)
	}
	meta := Meta{ID: "far", Node: "laptop", Dir: w.Path, Worktree: w.Path, Repo: repo, Branch: w.Branch, RepoBranch: "main"}
	if err := CheckSessionDir(meta); err == nil {
		t.Fatal("CheckSessionDir made another node's worktree here")
	}
	if _, err := os.Stat(w.Path); !os.IsNotExist(err) {
		t.Errorf("a folder was made: %v", err)
	}
}

// A program that is there but will not run (permission denied) is not
// "not installed", even when its name is not on PATH.
func TestStartFailureRefusedIsNotMissing(t *testing.T) {
	cmd := "paddock-test-no-such-program"
	denied := fmt.Errorf("start %s: %w", cmd, &os.PathError{Op: "fork/exec", Path: "/x/" + cmd, Err: os.ErrPermission})
	got := startFailure("X", cmd, "", denied, 0, "").Error()
	if !strings.Contains(got, "refused to start") || strings.Contains(got, "not installed") {
		t.Fatalf("permission denied worded as %q", got)
	}
}
