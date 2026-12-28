package nui

import (
	"paddock/app/client"
	"paddock/app/nui/kit/grid"
)

// Backend is everything the native views need from the outside world. The
// desktop and phone apps implement it once over their data source and
// shell (package main, nativeui.go); the browser build and the tests
// use SourceBackend over sample.New (client/sample). Pages never talk to package main.
//
// Data and actions go through Source(): the workspace, a session, Prompt,
// Answer, Control, and the optional interfaces of package client by type
// assertion (client.SessionAPI, client.TeamAPI, client.WorkspaceAPI, …).
// Read through App.Load and act through App.Do, which keep both off the
// main thread.
//
// What only the shell can do (terminals, web views, the app's own
// updates, pairing) is in the optional interfaces below: a page checks
// for one with a type assertion on App.Backend() and hides what is
// missing (the browser build has none of them).
type Backend interface {
	// Source is the current data source. It changes when the user switches
	// sources (SetSource); the App asks for it again on every Load.
	Source() client.Source
	// SetSource switches to "mock", "live" or "hub" (Settings › Data).
	SetSource(kind string) error

	// Settings are the user's choices; SaveSettings stores them (the data
	// source and the paired Hub change through SetSource only) and returns
	// what was stored.
	Settings() Settings
	SaveSettings(Settings) (Settings, error)

	// Platform says where the views run.
	Platform() Platform

	// Subscribe calls fn, from any goroutine, for every change: the
	// workspace, a session's conversation, the settings. It returns a
	// function that stops it. The App forwards changes to the main thread.
	Subscribe(fn func(Event)) (stop func())
}

// Event is a change the views refresh on, the same three events the web
// pages listen to (workspace:changed, session:changed, settings:changed).
type Event struct {
	Kind      EventKind
	SessionID string // for EventSession
	// Workspace, with EventWorkspace, is the workspace the backend just
	// read: the App shows it rather than read it again. Unchanged says it
	// shows nothing new (client.WatchHash): what the pages loaded stays.
	Workspace *client.Workspace
	Unchanged bool
}

// CachedWorkspace is a Backend that already holds a workspace when the
// App attaches (read at start, or the last one kept on this device): the
// first frame shows it instead of a loading screen.
type CachedWorkspace interface {
	CachedWorkspace() *client.Workspace
}

// EventKind names what changed.
type EventKind int

const (
	// EventWorkspace: read the workspace again (and what derives from it).
	EventWorkspace EventKind = iota
	// EventSession: one session's conversation changed (Event.SessionID).
	EventSession
	// EventSettings: the settings changed.
	EventSettings
	// EventSource: the data source was switched: everything is stale.
	EventSource
)

// Settings mirror the app's settings.json (package main's Settings), with
// the same JSON names.
type Settings struct {
	// HomeGrid is the Overview's arranged grid (GridLayout, JSON): a
	// computer's columns and a phone's list. "" until arranged. Read
	// only to convert it into Overview.
	HomeGrid string `json:"home_grid,omitempty"`
	// Overview is the Overview's widget grid, a computer's and a phone's
	// apart (SPEC §2). A nil side was never arranged; the older HomeGrid
	// is converted into it once, when read (pages/home).
	Overview *OverviewLayout `json:"overview,omitempty"`
	// NavLayout is the sidebar's arrangement (NavLayout, JSON): the Work
	// and Resources groups' order and the hidden pages; a computer's and a
	// phone's apart. "" until arranged.
	NavLayout string         `json:"nav_layout,omitempty"`
	Source    string         `json:"source"` // mock | live | hub
	Hub       string         `json:"hub,omitempty"`
	Theme     string         `json:"theme"` // system | light | dark
	Onboarded bool           `json:"onboarded"`
	Notify    NotifySettings `json:"notify"`
	Accent    string         `json:"accent,omitempty"`   // #rrggbb
	Language  string         `json:"language,omitempty"` // zh | en | "" (the system's)
	// WorkingEnter is what Enter does with a message while the agent
	// works: "steer" (into the running turn, for agents that take it) or
	// "" (queue it, which every agent can).
	WorkingEnter string `json:"working_enter,omitempty"`
	// PairButtonOff hides the top bar's Pair your phone button, once a
	// phone is paired (Devices keeps the card).
	PairButtonOff bool `json:"pair_button_off,omitempty"`
	// TurnsOpen: a conversation's finished turns show all their work.
	// Off, they fold to the message, "Worked for 4 min · 32 steps" and the
	// answer (folded by default; the switch is in Settings › General).
	TurnsOpen bool `json:"turns_open,omitempty"`
}

// OverviewLayout is the Overview's widgets, placed on a computer's six
// columns (Desk) and a phone's two (Phone).
type OverviewLayout struct {
	Desk  []grid.Placement `json:"desk,omitempty"`
	Phone []grid.Placement `json:"phone,omitempty"`
}

// NotifySettings choose which events notify.
type NotifySettings struct {
	Approvals bool `json:"approvals"`
	Done      bool `json:"done"`
	Errors    bool `json:"errors"`
	Quota     bool `json:"quota"`
	Mentions  bool `json:"mentions"`
}

// DefaultSettings are a first launch's.
func DefaultSettings() Settings {
	return Settings{Source: "mock", Theme: "system",
		Notify: NotifySettings{Approvals: true, Done: true, Errors: true, Quota: true, Mentions: true}}
}

// Platform says where the views run (package main's PlatformInfo).
type Platform struct {
	OS           string // darwin | windows | linux | ios | android | js
	Phone        bool
	Browser      bool // the WebAssembly build in a web page
	ShellVersion string
	// Release is this app's Paddock release (0.0.6), "dev" for a
	// development build: what the Hub's release is compared with.
	Release string
	// Sample: the sample workspace is offered (development builds, the
	// website, and a phone not paired with a Hub yet, release builds
	// included: "Look around first"). It can change while the app runs.
	Sample bool
	// SystemLanguage is the system's language, "zh" or "en", which
	// Settings.Language "" follows.
	SystemLanguage string
	// NoSampleChip: the phone layout leaves out its Sample workspace
	// chip. The website's phone demo, inside a page that already says it
	// is a demo, where the chip took the title's room.
	NoSampleChip bool
}

// ── Optional abilities of the shell ─────────────────────────

// Terminals opens native terminal windows (desktop).
type Terminals interface {
	// OpenTerminal shows a session's agent in its own TUI ("" opens a
	// plain shell).
	OpenTerminal(sessionID string) error
	// OpenMachineShell opens a shell on a machine: this one when node is
	// "", else one of the Hub's machines by name.
	OpenMachineShell(node, label string) error
}

// DeviceStorage is what this device keeps for itself, apart from the Hub's
// disk: the workspaces it kept of paired Hubs (shown at once as the app
// opens) and Paddock's leftovers in the temporary folder.
type DeviceStorage interface {
	DeviceUse() DeviceUse
	// ClearDeviceCache deletes the kept workspaces and the old temporary
	// files; Hubs stay paired.
	ClearDeviceCache()
}

// DiskAccess is macOS's Full Disk Access for this app (desktop, Mac).
// Without it macOS asks on this Mac's screen the first time an agent reads
// a removable or network disk, the Desktop, Documents or Downloads, and the
// agent stands still until someone clicks.
type DiskAccess interface {
	// NeedsDiskAccess: this is a Mac that has not given it.
	NeedsDiskAccess() bool
	// OpenDiskAccess opens the system's settings where it is given.
	OpenDiskAccess() error
}

// DeviceUse is DeviceStorage's sizes, in bytes.
type DeviceUse struct {
	Workspaces int64 // the kept workspaces
	Hubs       int   // how many Hubs they are of
	Temp       int64 // Paddock's temporary files here
}

// DockTab is a terminal in the panel docked under the page.
type DockTab struct {
	ID, Title string
	Active    bool
	Popped    bool // in a window of its own: selecting it brings that forward
}

// TerminalDock is the desktop's terminal panel: terminals open as its
// tabs; one can pop out into a window of its own. DockTabs and DockOpen
// are read in bindings: the shell keeps them in signals.
type TerminalDock interface {
	DockTabs() []DockTab
	DockOpen() bool
	SetDockOpen(open bool)
	SelectDockTab(id string)
	// DockView draws tab id's terminal, filling the room it is given.
	DockView(id string)
	CloseDockTab(id string)
	PopOutDockTab(id string)
	NewDockShell()
}

// SessionShells opens a shell in a session's worktree (desktop): a
// terminal of the Hub's terminal service, else a local one.
type SessionShells interface {
	OpenShell(sessionID string) error
}

// ShellUpdates checks for a new version of the app itself (desktop).
type ShellUpdates interface {
	CheckShellUpdate() error
}

// AppMenu is the app's menu where there is no menu bar (Windows and
// Linux: the window draws its own top bar): the top bar's ☰ draws it in
// the window, as the app's other menus are (a system popup looked of
// another app, and a GTK popup's own loop held the main thread).
type AppMenu interface {
	AppMenuItems() []AppMenuItem
}

// AppMenuItem is an item of the app's menu: a label, its shortcut as text
// ("Ctrl+N", "" for none) and what it does; or a submenu (Sub); or a line
// between groups (Sep).
type AppMenuItem struct {
	Label, Keys string
	Run         func()
	Sub         []AppMenuItem
	Sep         bool
}

// FileURLs turns a deliverable or attachment ref ("dlv:<id>", "att:<hash>")
// into a URL a web view in the window can load (the app's origin serves
// them at /_files/). Hosts without a web origin (the browser build) don't
// implement it: read the bytes with Source().File instead.
type FileURLs interface {
	FileURL(ref string) string
}
