//go:build unix

package claudebridge

import (
	"os/exec"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// startTerm runs path in a pseudo-terminal of its own (creack/pty): a new
// session with the terminal as its controlling one, so ending it hangs up
// on Claude Code and what it runs.
func startTerm(path string, args, env []string, dir string) (*term, error) {
	cmd := exec.Command(path, args...)
	cmd.Env, cmd.Dir = env, dir
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: termCols, Rows: termRows})
	if err != nil {
		return nil, err
	}
	t := newTerm()
	t.pty = f
	t.stop = func() {
		select {
		case <-t.exited:
			return
		default:
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-t.exited:
		case <-time.After(3 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}
	go func() {
		err := cmd.Wait()
		t.ended(err, false)
		_ = f.Close()
	}()
	go t.read()
	return t, nil
}
