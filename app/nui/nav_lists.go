package nui

import (
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sidebar's memory between launches (frame.tsx keeps it in
// localStorage): the rail chosen, and the tree's rows opened and closed.
// The shell keeps it through UIState; without one (the browser build) it
// lasts as long as the App.

type navMemory struct {
	Rail   bool     `json:"rail,omitempty"`
	Closed []string `json:"closed,omitempty"`
	Opened []string `json:"opened,omitempty"`
}

// navSaved is navMemory as a value that compares: the keys joined.
type navSaved struct {
	rail           bool
	closed, opened string
}

func (n *navState) saved() navSaved {
	m := navSaved{rail: n.collapsed.Get()}
	folds := n.folds.Get()
	for _, k := range slices.Sorted(maps.Keys(folds)) {
		if folds[k] {
			m.opened += k + "\n"
		} else {
			m.closed += k + "\n"
		}
	}
	return m
}

func (m navSaved) memory() navMemory {
	keys := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	}
	return navMemory{Rail: m.rail, Closed: keys(m.closed), Opened: keys(m.opened)}
}

// loadNav reads the sidebar's memory (once: the App calls it at New).
func (a *App) loadNav() {
	var m navMemory
	if !a.LoadPref("nav", &m) {
		return
	}
	a.nav.collapsed.Set(m.Rail)
	a.nav.setFolds(func(f map[string]bool) {
		for _, k := range m.Closed {
			f[k] = false
		}
		for _, k := range m.Opened {
			f[k] = true
		}
	})
}

// ShellUpdateInfo says whether a newer version of the app is available
// (desktop: the app's updater found one). The backend reports a change
// of it as EventSettings.
type ShellUpdateInfo interface {
	AvailableShellVersion() string
}

// ShellRestart says that a newer version of the app was installed in the
// background and starts with the next launch (desktop). The backend
// reports a change of it as EventSettings.
type ShellRestart interface {
	// InstalledShellVersion is that version, "" for none.
	InstalledShellVersion() string
	// RestartStops says what a restart stops for now, "" for nothing. It
	// may take a moment: never call it from a view or a handler.
	RestartStops() string
	// RestartShell restarts the app.
	RestartShell()
}

// appUpdateRow is the line above Settings about a newer app: one that can
// be installed ("Paddock 0.0.2 available · Update", which opens the
// updater), or one already installed, which starts with the next launch.
func (a *App) appUpdateRow(rail bool) {
	type newer struct{ available, installed string }
	ui.DynamicOn(func() newer {
		a.settings.Get() // the updater tells of one as a change of the settings
		var n newer
		if info, ok := a.b.(ShellUpdateInfo); ok {
			n.available = info.AvailableShellVersion()
		}
		if r, ok := a.b.(ShellRestart); ok {
			n.installed = r.InstalledShellVersion()
		}
		return n
	}, func(n newer) {
		up, canUpdate := a.b.(ShellUpdates)
		switch {
		case a.platform.Phone: // its store's
		case n.installed != "":
			a.installedRow(rail, n.installed)
		case n.available != "" && canUpdate:
			label := T("Paddock {0} available", n.available)
			updateButton(rail, label, T("Update")).OnClick(func() {
				go func() {
					if err := up.CheckShellUpdate(); err != nil {
						a.Update(func() { a.Toast(ErrText(err)) })
					}
				}()
			})
		}
	})
}

// updateButton is the line as one button: label · do, on the rail an icon
// with a dot.
func updateButton(rail bool, label, do string) ui.Element {
	k := Tok()
	b := ui.ButtonBase().Style(s.Height(32), s.Radius(RItem), s.Gap(8), s.Justify(s.Start), s.Padding(0, 10), s.TextColor(k.AccentInk), s.FontSize(FSSm), s.Hover(s.Background(k.AccentSoft))).
		Label(label + " · " + do).Tooltip(label)
	if rail {
		b.Style(s.Padding(0), s.Justify(s.Center))
	}
	return b.Children(func() {
		Icon("arrow.down.circle", 16)
		if rail {
			Dot(k.Accent, 7).Style(s.Position(s.Absolute), s.Top(6), s.Right(14))
			return
		}
		ui.Text(label).Style(s.SingleLine(true), s.Shrink(1))
		ui.Text("· "+do).Style(s.FontWeight(600), s.SingleLine(true), s.NoShrink(true))
	})
}

// installedRow says that version v is installed and starts with a restart,
// with the button that restarts.
func (a *App) installedRow(rail bool, v string) {
	k := Tok()
	label, do := T("Paddock {0} is installed. Restart to use it.", v), T("Restart now")
	busy := ui.NewSignal(false)
	restart := func() { a.restartInto(busy, v) }
	if rail {
		updateButton(true, label, do).OnClick(restart)
		return
	}
	ui.Column().Style(s.Gap(6), s.Padding(8, 10), s.Radius(RItem), s.Background(k.AccentSoft), s.NoShrink(true)).Children(func() {
		ui.Text(label).Style(s.FontSize(FSSm), s.TextColor(k.AccentInk))
		Btn(do, "", BtnPrimary, BtnSm).Style(s.AlignSelf(s.Start)).Disabled(busy).OnClick(restart)
	})
}

// restartInto restarts the app; when that stops something (agents working
// here, devices on this Hub) it says so first.
func (a *App) restartInto(busy *ui.Signal[bool], v string) {
	r := a.b.(ShellRestart)
	if busy.Peek() {
		return
	}
	busy.Set(true)
	a.Background(func() {
		stops := r.RestartStops()
		a.Update(func() {
			busy.Set(false)
			if stops == "" {
				r.RestartShell()
				return
			}
			a.Confirm(Question{Title: T("Restart into Paddock {0}?", v), Text: stops, OK: T("Restart now"), Keep: T("Later"), Safe: true, Do: r.RestartShell})
		})
	})
}
