//go:build windows

package claudebridge

import (
	"os/exec"
	"time"

	gopty "github.com/aymanbagabas/go-pty"
)

// startTerm runs path in a pseudo console (ConPTY, through
// github.com/aymanbagabas/go-pty). Ending it closes the console, as a
// closed window tells Claude Code, then kills it after 3s (magpie's
// term_windows.go).
func startTerm(path string, args, env []string, dir string) (*term, error) {
	if p, err := exec.LookPath(path); err == nil {
		path = p
	}
	p, err := gopty.New()
	if err != nil {
		return nil, err
	}
	if err := p.Resize(termCols, termRows); err != nil {
		p.Close()
		return nil, err
	}
	cmd := p.Command(path, args...)
	cmd.Env, cmd.Dir = env, dir
	if err := cmd.Start(); err != nil {
		p.Close()
		return nil, err
	}
	t := newTerm()
	t.pty = p
	t.stop = func() {
		select {
		case <-t.exited:
			return
		default:
		}
		_ = p.Close()
		select {
		case <-t.exited:
		case <-time.After(3 * time.Second):
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		}
	}
	go func() {
		err := cmd.Wait()
		t.ended(err, true)
		_ = p.Close()
	}()
	go t.read()
	return t, nil
}
