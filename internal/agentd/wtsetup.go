package agentd

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"paddock/internal/proc"
)

// A project's worktree setup (docs/WORKTREES.md): a command the person set
// for the project (the Hub's project settings) runs once in each new
// worktree of it, after the files .worktreeinclude names were copied in.
// Its output goes to the log; a failure is logged and nothing else.

// setupTimeout bounds a setup command.
const setupTimeout = 10 * time.Minute

// SetWorktreeSetup gives the setup command of the project whose main
// checkout is repo ("" none).
func (m *Manager) SetWorktreeSetup(f func(repo string) string) { m.setup.Store(&f) }

// setupRuns are the setup commands still running (tests wait for them).
var setupRuns sync.WaitGroup

// SetupRun is the last run of a project's setup command in one of its
// worktrees (the project sheet shows it).
type SetupRun struct {
	Session string        `json:"session"`
	Dir     string        `json:"dir"`
	Command string        `json:"command"`
	Started time.Time     `json:"started"`
	Took    time.Duration `json:"took"`
	Running bool          `json:"running,omitempty"`
	OK      bool          `json:"ok"`
	Error   string        `json:"error,omitempty"`
	Output  string        `json:"output,omitempty"` // the last 16 KB
}

// setupLast holds the last SetupRun of each repository (its main checkout).
var setupLast sync.Map

// LastSetup is the last run of the setup command in a new worktree of the
// repository whose main checkout is repo.
func (m *Manager) LastSetup(repo string) (SetupRun, bool) {
	if r, err := filepath.EvalSymlinks(repo); err == nil {
		repo = r
	}
	v, ok := setupLast.Load(repo)
	if !ok {
		return SetupRun{}, false
	}
	return v.(SetupRun), true
}

func noteSetup(repo string, r SetupRun) {
	if rr, err := filepath.EvalSymlinks(repo); err == nil {
		repo = rr
	}
	setupLast.Store(repo, r)
}

// runSetup runs the setup command of repo's project in the new worktree
// dir of session id, in the background.
func (m *Manager) runSetup(id, repo, dir string) {
	f := m.setup.Load()
	if f == nil || *f == nil {
		return
	}
	cmdline := (*f)(repo)
	if cmdline == "" {
		return
	}
	setupRuns.Add(1)
	run := SetupRun{Session: id, Dir: dir, Command: cmdline, Started: time.Now().UTC(), Running: true}
	noteSetup(repo, run)
	go func() {
		defer setupRuns.Done()
		ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
		defer cancel()
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = proc.Hide(exec.CommandContext(ctx, "cmd", "/C", cmdline))
		} else {
			cmd = proc.Hide(exec.CommandContext(ctx, "sh", "-c", cmdline))
		}
		cmd.Dir = dir
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		start := time.Now()
		err := cmd.Run()
		text := out.String()
		if len(text) > 16<<10 {
			text = "…" + text[len(text)-16<<10:]
		}
		run.Running, run.Took, run.Output, run.OK = false, time.Since(start).Round(time.Millisecond), text, err == nil
		if err != nil {
			run.Error = err.Error()
		}
		noteSetup(repo, run)
		if err != nil {
			m.log.Warn("worktree setup failed", "session", id, "dir", dir, "command", cmdline, "err", err, "took", time.Since(start), "output", text)
			return
		}
		m.log.Info("worktree setup ran", "session", id, "dir", dir, "command", cmdline, "took", time.Since(start), "output", text)
	}()
}
