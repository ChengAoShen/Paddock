//go:build unix

package claudetui

import (
	"os/exec"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// StartTerm runs path in a pseudo-terminal of its own (creack/pty): a new
// session with the terminal as its controlling one, so ending it hangs up
// on Claude Code and what it runs.
func StartTerm(path string, args, env []string, dir string) (*Term, error) {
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
