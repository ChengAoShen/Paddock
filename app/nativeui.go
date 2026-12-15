package main

import (
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"paddock/app/client"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/all"
	"paddock/internal/tempfiles"
)

// The UI is package nui, native views in the desktop window and the
// phone's tabs; nuiBackend is its Backend over the data source and the
// shell.

// nuiApp is the native UI's state, once a window shows it.
var nuiApp *nui.App

// newNativeApp makes the App.
func newNativeApp(start string) *nui.App {
	nuiApp = nui.New(nuiBackend{}, nui.Options{Start: start})
	return nuiApp
}

// ── Change events for the native UI ─────────────────────────

var (
	nuiSubsMu sync.Mutex
	nuiSubs   = map[int]func(nui.Event){}
	nuiNext   int
)

// nativeNotify tells the native UI what changed: the workspace, a
// session, the settings, the source.
func nativeNotify(e nui.Event) {
	nuiSubsMu.Lock()
	fns := make([]func(nui.Event), 0, len(nuiSubs))
	for _, fn := range nuiSubs {
		fns = append(fns, fn)
	}
	nuiSubsMu.Unlock()
	for _, fn := range fns {
		fn(e)
	}
}

// nuiBackend is nui.Backend over the data source (data) and the shell.
type nuiBackend struct{}

func (nuiBackend) Source() client.Source { return data.source() }

// CachedWorkspace is the workspace the data source last read (nui.CachedWorkspace).
func (nuiBackend) CachedWorkspace() *client.Workspace { return data.cached() }
func (nuiBackend) SetSource(kind string) error        { return data.SetSource(kind) }

func (nuiBackend) Settings() nui.Settings { return toNui(settings.get()) }

func (nuiBackend) SaveSettings(n nui.Settings) (nui.Settings, error) {
	return toNui(shell.SaveSettings(fromNui(n))), nil
}

func (nuiBackend) Platform() nui.Platform {
	return nui.Platform{OS: runtime.GOOS, Phone: isPhone(), ShellVersion: shellVersion(), Release: appRelease(),
		Sample: sampleAllowed(), SystemLanguage: systemLanguage()}
}

func (nuiBackend) Subscribe(fn func(nui.Event)) func() {
	nuiSubsMu.Lock()
	id := nuiNext
	nuiNext++
	nuiSubs[id] = fn
	nuiSubsMu.Unlock()
	return func() {
		nuiSubsMu.Lock()
		delete(nuiSubs, id)
		nuiSubsMu.Unlock()
	}
}

// Terminals (desktop): the shell opens its windows on the main thread.
func (nuiBackend) OpenTerminal(sessionID string) error {
	if shell.onTerminal == nil {
		return errNoTerminal
	}
	mygo.RunOnMain(func() { _ = shell.OpenTerminal(sessionID) })
	return nil
}

func (nuiBackend) OpenMachineShell(node, label string) error {
	if shell.onTerminal == nil || desktop == nil {
		return errNoTerminal
	}
	mygo.RunOnMain(func() { _ = shell.OpenMachineShell(node, label) })
	return nil
}

// OpenSignIn opens the terminal of a program's own login (nui.SignInTerminal).
func (nuiBackend) OpenSignIn(kind, home, label string) error {
	if shell.onTerminal == nil || desktop == nil || !hubTerminalsAvailable() {
		return errNoTerminal
	}
	mygo.RunOnMain(func() { _ = shell.OpenSignIn(kind, home, label) })
	return nil
}

// OpenShell opens a shell in the session's worktree.
func (nuiBackend) OpenShell(sessionID string) error {
	if shell.onTerminal == nil || desktop == nil {
		return errNoTerminal
	}
	mygo.RunOnMain(func() { _ = shell.OpenShell(sessionID) })
	return nil
}

func (nuiBackend) CheckShellUpdate() error { return shell.CheckShellUpdate() }

func (nuiBackend) ShowAppMenu(x, y int) { shell.ShowAppMenu(x, y) }

// DeviceStorage: what this device keeps (wscache.go).
func (nuiBackend) DeviceUse() nui.DeviceUse {
	b, n := workspaceCacheUse()
	return nui.DeviceUse{Workspaces: b, Hubs: n, Temp: tempfiles.Bytes()}
}

func (nuiBackend) ClearDeviceCache() {
	clearWorkspaceCache()
	// what of Paddock's in the temporary folder is over an hour old
	tempfiles.Sweep(time.Now().Add(tempfiles.MaxAge - time.Hour))
}

func (nuiBackend) FileURL(ref string) string { return fileURL(ref) }

func (nuiBackend) MediaURL(ref, kind string) string { return mediaURL(ref, kind) }

var (
	_ nui.Terminals     = nuiBackend{}
	_ nui.SessionShells = nuiBackend{}
	_ nui.ShellUpdates  = nuiBackend{}
	_ nui.AppMenu       = nuiBackend{}
	_ nui.FileURLs      = nuiBackend{}
	_ nui.MediaURLs     = nuiBackend{}
	_ nui.DeviceStorage = nuiBackend{}
)

func toNui(s Settings) nui.Settings {
	return nui.Settings{
		HomeGrid: s.HomeGrid, Overview: s.Overview, NavLayout: s.NavLayout,
		Source: s.Source, Hub: s.Hub, Theme: s.Theme, Onboarded: s.Onboarded,
		Notify: nui.NotifySettings(s.Notify),
		Accent: s.Accent, Language: s.Language, WorkingEnter: s.WorkingEnter,
		PairButtonOff: s.PairButtonOff, TurnsOpen: s.TurnsOpen,
	}
}

func fromNui(s nui.Settings) Settings {
	return Settings{
		HomeGrid: s.HomeGrid, Overview: s.Overview, NavLayout: s.NavLayout,
		Source: s.Source, Hub: s.Hub, Theme: s.Theme, Onboarded: s.Onboarded,
		Notify: NotifySettings(s.Notify),
		Accent: s.Accent, Language: s.Language, WorkingEnter: s.WorkingEnter,
		PairButtonOff: s.PairButtonOff, TurnsOpen: s.TurnsOpen,
	}
}

// systemLanguage is the system's language, "zh" or "en", whatever the
// setting (uiLanguage without it).
// preferredLanguages is the OS's language list; a seam, because mygo
// waits for a main loop that tests do not run.
var preferredLanguages = func() []string { return mygo.App.PreferredLanguages() }

func systemLanguage() string {
	for _, k := range []string{"PADDOCK_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			if strings.HasPrefix(strings.ToLower(v), "zh") {
				return "zh"
			}
			return "en"
		}
	}
	return osLanguage(preferredLanguages())
}
