//go:build !windows

package selfupdate

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// stopProcess asks pid to end (SIGTERM: the services shut down cleanly,
// agentd stops its agents) and kills it after wait.
func stopProcess(pid int, wait time.Duration) {
	_ = syscall.Kill(pid, syscall.SIGTERM)
	deadline := time.Now().Add(wait)
	for alive(pid) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if alive(pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		for i := 0; i < 40 && alive(pid); i++ {
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// startDetached starts cmd in a session of its own, so that it outlives
// the process that started it.
func startDetached(cmd *exec.Cmd) (exited <-chan struct{}, err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }() // reaped when it exits, while this process runs
	return done, nil
}
