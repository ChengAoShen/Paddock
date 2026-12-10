// Package checkcmd runs a check command in a project: a shell line that
// passes when it exits 0 (the project's tests, a deploy check). It has no
// Paddock dependencies, so agentd (a goal's optional check) and the
// workflow engine (a watch's deploy check) can both use it.
package checkcmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"paddock/internal/proc"
	"runtime"
	"time"
)

// DefaultTimeout is how long a command runs when given no timeout.
const DefaultTimeout = 10 * time.Minute

// Run runs a command line in dir (sh -c; cmd /c on Windows) and returns
// its combined output (the last 64 KiB) and exit code. err is set when it
// could not run or timed out, not for a non-zero exit.
func Run(ctx context.Context, dir, line string, timeout time.Duration) (string, int, error) {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = proc.Hide(exec.CommandContext(ctx, "cmd", "/c", line))
	} else {
		cmd = proc.Hide(exec.CommandContext(ctx, "sh", "-c", line))
	}
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PADDOCK_WORKFLOW=1", "CI=1")
	cmd.WaitDelay = 5 * time.Second
	buf := tailBuffer{max: 64 << 10}
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return buf.String(), -1, fmt.Errorf("`%s` timed out after %s", line, timeout)
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return buf.String(), ee.ExitCode(), nil
		}
		if ctx.Err() != nil {
			return buf.String(), -1, ctx.Err()
		}
		return buf.String(), -1, err
	}
	return buf.String(), 0, nil
}

// Tail is the last n bytes of s, marked with "…" when cut.
func Tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

// tailBuffer keeps the last max bytes written.
type tailBuffer struct {
	b   []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = append(t.b[:0:0], t.b[len(t.b)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.b) }
