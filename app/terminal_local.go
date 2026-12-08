//go:build !ios && !android

package main

import (
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

// localTerminals are pseudo-terminals on this machine (libghostty-vt).
type localTerminals struct{}

type localTerm struct{ t *terminal.Terminal }

func (localTerminals) Open(s termSpec) (termSession, error) {
	t, err := terminal.New(terminal.Options{ShellIntegration: true, Dir: s.Dir, Command: s.Command, Env: s.Env, Theme: terminal.DarkTheme()})
	if err != nil {
		return nil, err
	}
	return localTerm{t}, nil
}

func (l localTerm) View(c *ui.Context) ui.Element { return terminal.View(c, l.t) }
func (l localTerm) Close()                        { l.t.Close() }
func (l localTerm) Done() <-chan struct{}         { return l.t.Done() }
func (l localTerm) Readonly() bool                { return false }

func (l localTerm) Exit() (int, bool) {
	select {
	case <-l.t.Done():
		return l.t.ExitCode(), true
	default:
		return 0, false
	}
}

func init() { terminals = localTerminals{} }
