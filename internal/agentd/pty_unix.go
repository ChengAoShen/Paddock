//go:build unix

package agentd

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// unixPTY is a program in a pseudo-terminal (creack/pty). The program
// leads a new session (setsid) with the terminal as its controlling one,
// so signals reach it and its children as a group.
type unixPTY struct {
	cmd  *exec.Cmd
	f    *os.File
	done chan struct{}
	code int
}

func startPTY(spec ptySpec) (ptyProc, error) {
	cmd := exec.Command(spec.Command, spec.Args...)
	cmd.Dir, cmd.Env = spec.Dir, spec.Env
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(spec.Cols), Rows: uint16(spec.Rows)})
	if err != nil {
		return nil, err
	}
	p := &unixPTY{cmd: cmd, f: f, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		p.code = exitCode(err)
		close(p.done)
	}()
	return p, nil
}

func (p *unixPTY) Read(b []byte) (int, error) {
	n, err := p.f.Read(b)
	if err != nil && errors.Is(err, syscall.EIO) {
		err = os.ErrClosed // Linux: the program closed its side
	}
	return n, err
}

func (p *unixPTY) Write(b []byte) (int, error) { return p.f.Write(b) }

func (p *unixPTY) Resize(cols, rows int) error {
	return pty.Setsize(p.f, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

// Redraw asks the program to draw its screen again, as after a resize
// (full-screen programs repaint on SIGWINCH).
func (p *unixPTY) Redraw() {
	if p.cmd.Process != nil {
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGWINCH)
	}
}

func (p *unixPTY) Pid() int { return p.cmd.Process.Pid }

// Kill hangs up the program (SIGHUP, as when a terminal closes), then
// kills its process group if it is still there after grace.
func (p *unixPTY) Kill(grace time.Duration) {
	pid := p.cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGHUP)
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(grace):
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = p.cmd.Process.Kill()
	}
}

func (p *unixPTY) Done() <-chan struct{} { return p.done }
func (p *unixPTY) ExitCode() int         { return p.code }
func (p *unixPTY) Close() error          { return p.f.Close() }

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return ee.ExitCode()
	}
	return -1
}

func defaultShell() (string, []string) {
	if s := os.Getenv("SHELL"); s != "" {
		return s, []string{"-l"}
	}
	for _, s := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(s); err == nil {
			return s, []string{"-l"}
		}
	}
	return "/bin/sh", nil
}
