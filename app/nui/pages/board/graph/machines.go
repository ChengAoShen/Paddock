package graph

import (
	s "github.com/egoist/mygo/style"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── Machines ──

type machine struct {
	name   string
	slot   int
	online bool
	dev    *client.Device
}

type machinesT struct {
	slot  map[string]int
	dev   map[string]*client.Device
	multi bool
	hub   string
}

func machinesOf(w *client.Workspace) machinesT {
	m := machinesT{slot: map[string]int{}, dev: map[string]*client.Device{}, hub: w.Hub.Name}
	add := func(n string) {
		if _, ok := m.slot[n]; n != "" && !ok {
			m.slot[n] = len(m.slot) % 6
		}
	}
	add(w.Hub.Name)
	for i := range w.Devices {
		d := &w.Devices[i]
		if d.Kind != "phone" && d.Kind != "desktop" {
			add(d.Name)
		}
		m.dev[d.Name] = d
	}
	used := map[string]bool{}
	for _, a := range w.Agents {
		n := a.Device
		if n == "" {
			n = w.Hub.Name
		}
		add(n)
		used[n] = true
	}
	m.multi = len(used) > 1
	return m
}

func (m machinesT) of(a *client.Agent) machine {
	name := a.Device
	if name == "" {
		name = m.hub
	}
	d := m.dev[name]
	return machine{name: name, slot: m.slot[name], dev: d, online: !a.Offline && (d == nil || d.Online)}
}

// machineColor is a machine's color slot, mixed from the theme's own (the
// design's blue in the mixes: the person's accent has no color to mix here).
func machineColor(k *nui.Tokens, slot int) s.Color {
	blue := s.Hex(nui.DefaultAccent)
	switch slot % 6 {
	case 1:
		return k.Gold
	case 2:
		return blue.Mix(k.Red, .55)
	case 3:
		return k.Green.Mix(blue, .3)
	case 4:
		return k.BlueFG
	case 5:
		return k.Orange.Mix(k.Gold, .4)
	}
	return k.Accent
}

// multi: cards say which machine they run on.
func (g *gview) multi() bool {
	return g.f().machines.multi && CurrentPrefs(g.p.App).GroupBy != ByDevice
}
