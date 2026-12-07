package main

import (
	"context"
	"os"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"paddock/app/client"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/all"
	"paddock/internal/hotupdate"
)

// The native UI (package nui) in place of the web pages, while it reaches
// parity: PADDOCK_UI=native shows it in the desktop window and the phone's
// tabs; the default stays the web pages (PADDOCK_UI=web).

// nativeUI tells whether the windows show the native UI.
func nativeUI() bool { return os.Getenv("PADDOCK_UI") == "native" }

// nuiApp is the native UI's state, when it shows.
var nuiApp *nui.App

// newNativeApp makes the App over the services the web pages call.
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

// nativeNotify tells the native UI what changed, as the pages hear
// workspace:changed, session:changed and settings:changed.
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

// nuiBackend is nui.Backend over the Paddock and Shell services.
type nuiBackend struct{}

func (nuiBackend) Source() client.Source       { return data.source() }
func (nuiBackend) SetSource(kind string) error { return data.SetSource(kind) }

func (nuiBackend) Settings() nui.Settings { return toNui(settings.get()) }

func (nuiBackend) SaveSettings(n nui.Settings) (nui.Settings, error) {
	return toNui(shell.SaveSettings(fromNui(n))), nil
}

func (nuiBackend) Platform() nui.Platform {
	return nui.Platform{OS: shell.Platform().OS, Phone: isPhone(), ShellVersion: shellVersion(),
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

// PageUpdates: the web page bundle.
func (nuiBackend) PagesStatus() nui.PagesStatus { return toNuiPages(shell.PagesStatus()) }

func (nuiBackend) CheckPages(ctx context.Context) (nui.PagesStatus, error) {
	st, err := shell.CheckPages(ctx)
	return toNuiPages(st), err
}

func (nuiBackend) UpdatePagesNow() error { return shell.UpdatePagesNow() }
func (nuiBackend) RollbackPages() error  { return shell.RollbackPages() }

func (nuiBackend) CheckShellUpdate() error { return shell.CheckShellUpdate() }

func (nuiBackend) ShowAppMenu(x, y int) { shell.ShowAppMenu(x, y) }

func (nuiBackend) FileURL(ref string) string { return fileURL(ref) }

var (
	_ nui.Terminals    = nuiBackend{}
	_ nui.PageUpdates  = nuiBackend{}
	_ nui.ShellUpdates = nuiBackend{}
	_ nui.AppMenu      = nuiBackend{}
	_ nui.FileURLs     = nuiBackend{}
)

func toNui(s Settings) nui.Settings {
	return nui.Settings{Source: s.Source, Hub: s.Hub, Theme: s.Theme, Onboarded: s.Onboarded, PagesChannel: s.PagesChannel,
		AutoUpdatePages: s.AutoUpdatePages, Notify: nui.NotifySettings(s.Notify), Mask: s.Mask, GatewayLAN: s.GatewayLAN,
		Accent: s.Accent, Language: s.Language}
}

func fromNui(s nui.Settings) Settings {
	return Settings{Source: s.Source, Hub: s.Hub, Theme: s.Theme, Onboarded: s.Onboarded, PagesChannel: s.PagesChannel,
		AutoUpdatePages: s.AutoUpdatePages, Notify: NotifySettings(s.Notify), Mask: s.Mask, GatewayLAN: s.GatewayLAN,
		Accent: s.Accent, Language: s.Language}
}

func toNuiPages(st hotupdate.Status) nui.PagesStatus {
	return nui.PagesStatus{Channel: st.Channel, Serving: st.Serving, Builtin: st.Builtin, Previous: st.Previous,
		Pending: st.Pending, PendingNotes: st.PendingNotes, Checked: st.Checked, LastError: st.LastError,
		LastRolledBack: st.LastRolledBack}
}

// systemLanguage is the system's language, "zh" or "en", whatever the
// setting (uiLanguage without it).
func systemLanguage() string {
	for _, k := range []string{"PADDOCK_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			if strings.HasPrefix(strings.ToLower(v), "zh") {
				return "zh"
			}
			return "en"
		}
	}
	if strings.HasPrefix(strings.ToLower(mygo.App.Locale()), "zh") {
		return "zh"
	}
	return "en"
}
