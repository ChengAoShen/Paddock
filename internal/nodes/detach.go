package nodes

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"paddock/internal/applog"
	"paddock/internal/netproxy"
	"paddock/internal/proc"
)

// EnvDetached marks the child of Detach.
const EnvDetached = "PADDOCK_DETACHED"

// Detach starts this executable again with args as a background process
// that survives the terminal or SSH session (setsid on Unix, a detached
// process on Windows), logging to home/agentd.log, and waits until it
// serves its API at addr.
func Detach(home string, args []string, addr string) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return 0, err
	}
	logPath := filepath.Join(home, "agentd.log")
	applog.RotateFile(logPath, applog.PlainLogMost)
	logf, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer logf.Close()
	mk := func() *exec.Cmd {
		cmd := proc.Hide(exec.Command(exe, args...))
		cmd.Env = append(os.Environ(), EnvDetached+"=1", "PADDOCK_HOME="+home)
		cmd.Stdout, cmd.Stderr = logf, logf
		detachAttr(cmd)
		return cmd
	}
	cmd := mk()
	if err := cmd.Start(); err != nil {
		if !retryDetach(cmd) {
			return 0, err
		}
		attr := cmd.SysProcAttr
		cmd = mk()
		cmd.SysProcAttr = attr
		if err := cmd.Start(); err != nil {
			return 0, err
		}
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-exited:
			return 0, fmt.Errorf("agentd exited (%v):\n%s", err, tail(logPath, 20))
		case <-time.After(150 * time.Millisecond):
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://"+addr+"/v1/agents", nil)
		res, err := netproxy.Local.Do(req)
		cancel()
		if err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				pid := cmd.Process.Pid
				_ = cmd.Process.Release()
				return pid, nil
			}
		}
	}
	return 0, fmt.Errorf("agentd did not start within 30s:\n%s", tail(logPath, 20))
}
