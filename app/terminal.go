package main

import (
	"errors"

	"github.com/egoist/mygo/ui"
)

// Terminal mode runs behind an interface: today a local pseudo-terminal
// (terminal_local.go, desktops only); a terminal service on the Hub (to
// reach agents on other machines) will plug in here as another
// implementation.

// termSpec says what a terminal runs.
type termSpec struct {
	Session string   // the session it belongs to, if any
	Program string   // agent program of the session
	Dir     string   // working directory ("" = home)
	Command []string // empty: the user's shell
}

// termSession is a running terminal.
type termSession interface {
	// View draws the terminal, filling the space it is given.
	View(c *ui.Context) ui.Element
	Close()
}

// terminalService starts terminals.
type terminalService interface {
	Open(spec termSpec) (termSession, error)
}

// terminals is the service in use; nil where there is none (phones).
var terminals terminalService

var errNoTerminal = errors.New("terminals are not available on this device")

func openTerm(spec termSpec) (termSession, error) {
	if terminals == nil {
		return nil, errNoTerminal
	}
	return terminals.Open(spec)
}
