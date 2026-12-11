package main

import (
	"errors"
)

// Shell is what the platform shells (desktop.go, phone.go) do for the
// native UI: terminals, the app's menu, settings, pairing, dialogs.
type Shell struct {
	// hooks the platform shells set.
	onTerminal func(sessionID string)
	onAppMenu  func(x, y int)
}

// ShowAppMenu pops the app's menu up at a point of the window: the top
// bar's menu button on Windows and Linux, whose hidden title bar has no
// menu bar.
func (s *Shell) ShowAppMenu(x, y int) {
	if s.onAppMenu != nil {
		s.onAppMenu(x, y)
	}
}

// OpenTerminal shows a session's agent in its native terminal (its own
// TUI), or a shell in its worktree.
func (s *Shell) OpenTerminal(sessionID string) error {
	if s.onTerminal == nil {
		return errors.New("this device has no terminal")
	}
	s.onTerminal(sessionID)
	return nil
}

// SaveSettings stores the settings and applies what changed.
func (s *Shell) SaveSettings(n Settings) Settings {
	old := settings.get()
	// The data source and node binding change through SetSource, pairing, and
	// this-node controls only.
	n.Source, n.Hub = old.Source, old.Hub
	if n.NodeOf == "" {
		n.NodeOf = old.NodeOf
	}
	saved := settings.update(func(st *Settings) { *st = n })
	if old.Theme != n.Theme {
		applyTheme(n.Theme)
	}
	return saved
}

// CheckShellUpdate opens the app's update window (desktop).
func (s *Shell) CheckShellUpdate() error { return checkShellUpdate() }
