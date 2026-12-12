//go:build windows

package agentd

import (
	"os"
	"os/exec"
	"time"

	gopty "github.com/aymanbagabas/go-pty"

	"paddock/internal/proc"
)

// winPTY is a program in a Windows pseudo console (ConPTY, through
// github.com/aymanbagabas/go-pty; Windows 10 1809 or later).
type winPTY struct {
	p    gopty.Pty
	cmd  *gopty.Cmd
	job  *proc.Job
	done chan struct{}
	code int
}

func startPTY(spec ptySpec) (ptyProc, error) {
	path, err := exec.LookPath(spec.Command)
	if err != nil {
		return nil, err
	}
	p, err := gopty.New()
	if err != nil {
		return nil, err
	}
	if err := p.Resize(spec.Cols, spec.Rows); err != nil {
		p.Close()
		return nil, err
	}
	cmd := p.Command(path, spec.Args...)
	cmd.Dir, cmd.Env = spec.Dir, spec.Env
	if err := cmd.Start(); err != nil {
		p.Close()
		return nil, err
	}
	w := &winPTY{p: p, cmd: cmd, job: proc.TrackProcess(cmd.Process.Pid), done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		_ = w.job.Close()
		w.code = 0
		if cmd.ProcessState != nil {
			w.code = cmd.ProcessState.ExitCode()
		} else if err != nil {
			w.code = -1
		}
		close(w.done)
	}()
	return w, nil
}

func (w *winPTY) Read(b []byte) (int, error)  { return w.p.Read(b) }
func (w *winPTY) Write(b []byte) (int, error) { return w.p.Write(b) }
func (w *winPTY) Resize(cols, rows int) error { return w.p.Resize(cols, rows) }
func (w *winPTY) Redraw()                     {} // ConPTY repaints on resize only
func (w *winPTY) Pid() int                    { return w.cmd.Process.Pid }

func (w *winPTY) Kill(grace time.Duration) {
	w.job.KillProcess(w.cmd.Process)
	select {
	case <-w.done:
	case <-time.After(grace):
	}
}

func (w *winPTY) Done() <-chan struct{} { return w.done }
func (w *winPTY) ExitCode() int         { return w.code }
func (w *winPTY) Close() error          { return w.p.Close() }

func defaultShell() (string, []string) {
	if s, err := exec.LookPath("pwsh.exe"); err == nil {
		return s, []string{"-NoLogo"}
	}
	if s, err := exec.LookPath("powershell.exe"); err == nil {
		return s, []string{"-NoLogo"}
	}
	if s := os.Getenv("ComSpec"); s != "" {
		return s, nil
	}
	return "cmd.exe", nil
}
