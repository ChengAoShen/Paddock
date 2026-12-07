package main

import (
	"context"
	"errors"
	"runtime"
	"sync"

	"github.com/egoist/mygo"

	"paddock/internal/hotupdate"
)

// Navigate tells the pages to go to a route, e.g. "/board?view=timeline".
var Navigate = mygo.NewEvent[string]("navigate")

// PagesStatusChanged tells the pages the hot-update state changed.
var PagesStatusChanged = mygo.NewEvent[hotupdate.Status]("pages:status")

// SettingsChanged tells the pages the settings changed.
var SettingsChanged = mygo.NewEvent[Settings]("settings:changed")

// InspectorToggled tells the pages to show or hide the inspector.
var InspectorToggled = mygo.NewEvent[bool]("inspector")

// PlatformInfo tells the pages where they run.
type PlatformInfo struct {
	OS           string `json:"os"`     // darwin | windows | linux | ios | android
	Layout       string `json:"layout"` // desktop | phone
	ShellVersion string `json:"shell_version"`
	// NativeChrome is true when the shell draws the sidebar, toolbar and
	// command palette, so the page draws none of its own.
	NativeChrome bool `json:"native_chrome"`
	// Terminal is true when the shell has a native terminal.
	Terminal bool `json:"terminal"`
	// Vibrancy is true when the window is transparent over the system's
	// material: the page leaves its background clear.
	Vibrancy bool `json:"vibrancy"`
	// Sample is true when this build offers the sample workspace
	// (development builds only).
	Sample bool `json:"sample"`
	// Language is the pages' language: "zh" or "en".
	Language string `json:"language"`
}

// RouteInfo is what the page tells the shell about the page shown.
type RouteInfo struct {
	Path  string `json:"path"`  // e.g. /board, /session/a-lead
	Title string `json:"title"` // the toolbar's title
	View  string `json:"view,omitempty"`
}

// Shell is the native shell's service: what the pages tell it and ask of
// it.
type Shell struct {
	mu    sync.Mutex
	route RouteInfo
	// hooks the platform shells set.
	onRoute    func(RouteInfo)
	onPalette  func()
	onTerminal func(sessionID string)
	onApproval func(id string)
	onReady    func(version string)
	onAppMenu  func(x, y int)
}

// ShowAppMenu pops the app's menu up at a point of the page: the top bar's
// menu button on Windows and Linux, whose hidden title bar has no menu bar.
func (s *Shell) ShowAppMenu(x, y int) {
	if s.onAppMenu != nil {
		s.onAppMenu(x, y)
	}
}

func (s *Shell) currentRoute() RouteInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.route
}

// Platform tells the pages where they run and what the shell draws.
func (s *Shell) Platform() PlatformInfo {
	phone := isPhone()
	return PlatformInfo{OS: runtime.GOOS, Layout: map[bool]string{true: "phone", false: "desktop"}[phone],
		ShellVersion: shellVersion(), NativeChrome: phone, Terminal: !phone && terminals != nil,
		Vibrancy: !phone && (runtime.GOOS == "darwin" || runtime.GOOS == "windows"), Sample: sampleAllowed(), Language: uiLanguage()}
}

// Ready is called once the pages rendered, with the version they were
// built as: it ends a new bundle's trial (or the shell rolls it back).
func (s *Shell) Ready(version string) bool {
	ok := pages != nil && pages.Ready(version)
	if s.onReady != nil {
		s.onReady(version)
	}
	broadcastPagesStatus()
	return ok
}

// SetRoute tells the shell which page shows, for its sidebar and toolbar.
func (s *Shell) SetRoute(r RouteInfo) {
	s.mu.Lock()
	s.route = r
	fn := s.onRoute
	s.mu.Unlock()
	if fn != nil {
		fn(r)
	}
}

// OpenPalette opens the native command palette (⌘K).
func (s *Shell) OpenPalette() {
	if s.onPalette != nil {
		s.onPalette()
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

// ShowApproval opens the native approval sheet for an approval.
func (s *Shell) ShowApproval(id string) bool {
	if s.onApproval == nil {
		return false
	}
	s.onApproval(id)
	return true
}

// Settings returns the user's settings.
func (s *Shell) Settings() Settings { return settings.get() }

// SaveSettings stores the settings and applies what changed.
func (s *Shell) SaveSettings(n Settings) Settings {
	old := settings.get()
	// The data source changes through SetSource and pairing only.
	n.Source, n.Hub = old.Source, old.Hub
	saved := settings.update(func(st *Settings) { *st = n })
	if old.Theme != n.Theme {
		applyTheme(n.Theme)
	}
	if old.PagesChannel != n.PagesChannel && pages != nil {
		_ = pages.SetChannel(n.PagesChannel)
		go checkPages(context.Background())
	}
	return saved
}

// PagesStatus reports the page bundles: which version is served, which
// is waiting for the next load.
func (s *Shell) PagesStatus() hotupdate.Status {
	if pages == nil {
		return hotupdate.Status{}
	}
	return pages.Status()
}

// CheckPages looks for a new page bundle now and downloads it.
func (s *Shell) CheckPages(ctx context.Context) (hotupdate.Status, error) {
	err := checkPages(ctx)
	return s.PagesStatus(), err
}

// UpdatePagesNow switches to the downloaded page bundle and reloads the
// pages.
func (s *Shell) UpdatePagesNow() error { return activatePages() }

// RollbackPages goes back to the previous page bundle.
func (s *Shell) RollbackPages() error {
	if pages == nil {
		return errors.New("no page updater")
	}
	if err := pages.Rollback(); err != nil {
		return err
	}
	reloadPages()
	return nil
}

// CheckShellUpdate opens the shell's update window (desktop).
func (s *Shell) CheckShellUpdate() error { return checkShellUpdate() }
