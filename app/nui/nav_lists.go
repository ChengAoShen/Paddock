package nui

import (
	"encoding/json"
	"sort"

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

type navPersist struct {
	loaded bool
	saved  string
}

func keysOf(m map[string]bool) []string {
	var ks []string
	for k, on := range m {
		if on {
			ks = append(ks, k)
		}
	}
	sort.Strings(ks)
	return ks
}

// loadNav reads the sidebar's memory, once.
func (a *App) loadNav() {
	p := &a.lists.nav
	if p.loaded {
		return
	}
	p.loaded = true
	st, ok := a.b.(UIState)
	if !ok {
		return
	}
	b := st.LoadUIState()
	var m struct {
		Nav navMemory `json:"nav"`
	}
	if len(b) == 0 || json.Unmarshal(b, &m) != nil {
		return
	}
	a.nav.collapsed = m.Nav.Rail
	for _, k := range m.Nav.Closed {
		a.nav.closed[k] = true
	}
	for _, k := range m.Nav.Opened {
		a.nav.opened[k] = true
	}
	p.saved = string(b)
}

// persistNav stores the sidebar's memory when it changed (called every
// frame the sidebar builds: the comparison is of a few short strings).
func (a *App) persistNav() {
	a.loadNav()
	st, ok := a.b.(UIState)
	if !ok {
		return
	}
	m := struct {
		Nav navMemory `json:"nav"`
	}{navMemory{Rail: a.nav.collapsed, Closed: keysOf(a.nav.closed), Opened: keysOf(a.nav.opened)}}
	b, _ := json.Marshal(m)
	if string(b) == a.lists.nav.saved {
		return
	}
	a.lists.nav.saved = string(b)
	if a.opts.Sync {
		_ = st.SaveUIState(b)
		return
	}
	go func() { _ = st.SaveUIState(b) }()
}

// ShellUpdateInfo says whether a newer version of the app is available
// (desktop: the app's updater found one). The backend reports a change
// of it as EventSettings.
type ShellUpdateInfo interface {
	AvailableShellVersion() string
}

// appUpdateRow is the line above Settings when a newer app is available:
// "Paddock 0.0.2 available · Update", which opens the updater; on the rail
// an icon with a dot.
func (a *App) appUpdateRow(c *ui.Context, k *Tokens, rail bool) {
	info, ok := a.b.(ShellUpdateInfo)
	up, ok2 := a.b.(ShellUpdates)
	if !ok || !ok2 {
		return
	}
	v := info.AvailableShellVersion()
	if v == "" {
		return
	}
	label := T("Paddock {0} available", v)
	b := ui.ButtonBase(c).Height(32).Radius(RItem).Gap(8).Justify(ui.Start).TextColor(k.AccentInk).Label(label + " · " + T("Update")).
		Tooltip(label)
	if b.Hovered() {
		b.Background(k.AccentSoft)
	}
	if rail {
		b.Padding(0).Justify(ui.Center)
	} else {
		b.Padding(0, 10)
	}
	b.Children(func() {
		Icon(c, "arrow.down.circle", 16)
		if rail {
			Dot(c, k.Accent, 7).Absolute().Top(6).Right(14)
			return
		}
		ui.Text(c, label).FontSize(FSSm).SingleLine().Shrink(1)
		ui.Text(c, "· "+T("Update")).FontSize(FSSm).FontWeight(600).SingleLine().Shrink(0)
	})
	if b.Clicked() {
		go func() {
			if err := up.CheckShellUpdate(); err != nil {
				a.Update(func() { a.Toast(ErrText(err)) })
			}
		}()
	}
}
