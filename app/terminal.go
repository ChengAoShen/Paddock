package main

import (
	"context"
	"errors"
	"sync"

	"github.com/egoist/mygo/ui"

	"paddock/internal/agentd"
	"paddock/internal/remote"
)

// Terminal mode runs behind an interface with two implementations: the
// Hub's terminal service (agentd's session terminals — the agent's own
// TUI, or shells in its worktree — reached through remote.Client, on the
// Hub machine or from a paired device; terminal_agentd.go) and a local
// pseudo-terminal (terminal_local.go), for the sample workspace and plain
// shells. Both draw with MyGo's terminal plugin, which only builds on
// desktops: phones have no terminals.

// termSpec says what a terminal runs.
type termSpec struct {
	Session string   // the session it belongs to, if any
	Program string   // agent program of the session
	Dir     string   // working directory ("" = home)
	Command []string // empty: the user's shell
	// Agentd is the session terminal to attach through the Hub: "agent"
	// (the agent's own TUI; the session switches to terminal mode) or
	// "shell". "" runs Command in a local pseudo-terminal.
	Agentd string
	// Env adds to a local terminal's environment ("KEY=value").
	Env []string
	// SignIn and Home: the Hub's machine terminal Agentd runs a program's
	// own login in Home, a sign-in home made for an account of kind
	// SignIn (agentd's TermRequest).
	SignIn, Home string
}

// termSession is a running terminal.
type termSession interface {
	// View draws the terminal, filling the space it is given.
	View(c *ui.Context) ui.Element
	// Close closes the view; a terminal on the Hub keeps running.
	Close()
	// Done is closed once the program ended or the connection was lost.
	Done() <-chan struct{}
	// Exit is the program's exit code once it ended; ok is false while it
	// runs, or when the connection ended without one.
	Exit() (code int, ok bool)
	// Readonly reports a view that may only watch (a device paired with
	// less than full permission).
	Readonly() bool
}

// terminalService starts terminals.
type terminalService interface {
	Open(spec termSpec) (termSession, error)
}

var (
	// terminals is the local service; nil where there is none (phones).
	terminals terminalService
	// hubTerminals attaches to the Hub's session terminals; nil where
	// terminals cannot be drawn (phones).
	hubTerminals terminalService
)

var errNoTerminal = errors.New("terminals are not available on this device")

func openTerm(spec termSpec) (termSession, error) {
	if spec.Agentd != "" && spec.Session != "" {
		if hubTerminals == nil {
			return nil, errNoTerminal
		}
		return hubTerminals.Open(spec)
	}
	if terminals == nil {
		return nil, errNoTerminal
	}
	return terminals.Open(spec)
}

// hubTerminalsAvailable reports whether the data source has the Hub's
// terminal service: this machine's agentd ("live") or a paired Hub.
func hubTerminalsAvailable() bool {
	k := data.source().Kind()
	return k == "live" || k == "hub"
}

var (
	localHubOnce sync.Once
	localHub     *remote.Client
)

// attachTerminal attaches to a session terminal of the data source's
// Hub: on this machine directly (remote.Local), else through the paired
// Hub's connection.
func attachTerminal(ctx context.Context, o agentd.TermOpen) (*agentd.TermConn, error) {
	switch data.source().Kind() {
	case "live":
		localHubOnce.Do(func() { localHub = remote.Local(localHubOptions()) })
		return localHub.Terminal(ctx, o)
	case "hub":
		c, _, err := link.connect(ctx, settings.get().Hub)
		if err != nil {
			return nil, err
		}
		return c.Terminal(ctx, o)
	}
	return nil, errors.New("the sample workspace has no Hub terminals")
}

// OpenMachineShell opens a shell on a machine of the workspace, in its own
// window: node "" is this one, else a machine of the Hub by its name.
func (s *Shell) OpenMachineShell(node, label string) error {
	if s.onTerminal == nil || desktop == nil {
		return errNoTerminal
	}
	desktop.openMachineShell(node, label)
	return nil
}

// OpenSignIn opens, in its own window, the terminal that runs a program's
// own login in a sign-in home on the Hub's machine (kind's account).
func (s *Shell) OpenSignIn(kind, home, label string) error {
	if s.onTerminal == nil || desktop == nil || !hubTerminalsAvailable() {
		return errNoTerminal
	}
	desktop.openSignIn(kind, home, label)
	return nil
}

// OpenShell opens a shell in a session's worktree in its own window: a
// terminal of the Hub's terminal service, else a local one.
func (s *Shell) OpenShell(sessionID string) error {
	if s.onTerminal == nil || desktop == nil {
		return errNoTerminal
	}
	desktop.openShell(sessionID)
	return nil
}
