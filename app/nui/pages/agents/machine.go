package agents

import (
	"cmp"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The machine the Agent programs page shows: one layout, the programs of
// one machine of the network, chosen at the top right (the first row on a
// phone). The Hub's are the workspace's Programs; another machine's are
// built from what it reports, so Install and Update act on it.

// pickedMachine is the machine picked in an app, kept for its run.
func pickedMachine(a *nui.App) *ui.Signal[string] {
	return nui.StateOf(a, "agents.machine", func() *ui.Signal[string] { return ui.NewSignal("") })
}

// machines are the workspace's machines that run agents: the Hub and its
// nodes, not the phones and computers paired to look at them.
func machines(w *client.Workspace) []client.Device {
	var out []client.Device
	for _, d := range w.Devices {
		if d.Perm == "" && d.Kind != "phone" && d.Kind != "desktop" {
			out = append(out, d)
		}
	}
	return out
}

// shownMachine is the machine whose programs show: the one picked while it
// is online, else this machine when it runs agents, else the Hub.
func shownMachine(picked string, ms []client.Device) (client.Device, bool) {
	if i := slices.IndexFunc(ms, func(d client.Device) bool { return d.ID == picked && d.Online }); i >= 0 {
		return ms[i], true
	}
	for _, ok := range []func(client.Device) bool{
		func(d client.Device) bool { return d.This && d.Online },
		func(d client.Device) bool { return d.Kind == "hub" },
		func(d client.Device) bool { return true },
	} {
		if i := slices.IndexFunc(ms, ok); i >= 0 {
			return ms[i], true
		}
	}
	return client.Device{}, false
}

// onHub is whether d is the Hub's machine, whose programs are the
// workspace's own (with their defaults and sign-in).
func onHub(d client.Device) bool { return d.Kind == "hub" }

// has is an agent program on one machine.
type has struct {
	known     bool // false: the machine is offline or never said
	installed bool
	version   string
}

func hasOf(d client.Device, id string) has {
	if !d.Online {
		return has{}
	}
	for _, x := range d.Installs {
		if x.ID == id {
			return has{known: true, installed: x.Installed, version: x.Version}
		}
	}
	if slices.Contains(d.Programs, id) {
		return has{known: true, installed: true}
	}
	// A machine that reported its programs lacks the ones it did not name.
	return has{known: len(d.Installs)+len(d.Programs) > 0}
}

// programsOn is the programs of machine d: the Hub's as the workspace has
// them; another machine's are the same programs (icon, installer, latest
// version) as that machine has them, and the ones only it names.
func programsOn(w *client.Workspace, d client.Device) []client.Program {
	if onHub(d) {
		return slices.Clone(w.Programs)
	}
	var out []client.Program
	seen := map[string]bool{}
	for _, pr := range w.Programs {
		seen[pr.ID] = true
		h := hasOf(d, pr.ID)
		pr.Device, pr.Installed, pr.Version = d.Name, h.installed, h.version
		if !h.installed {
			pr.Latest = ""
		}
		out = append(out, pr)
	}
	for _, x := range d.Installs {
		if !seen[x.ID] && x.Installed {
			seen[x.ID] = true
			out = append(out, client.Program{ID: x.ID, Name: cmp.Or(x.Name, x.ID), Device: d.Name, Installed: true, Version: x.Version})
		}
	}
	return out
}

// alsoOn is the other machines (online, said so) that have program id.
func alsoOn(ms []client.Device, cur client.Device, id string) []client.Device {
	var out []client.Device
	for _, d := range ms {
		if d.ID != cur.ID && hasOf(d, id).installed {
			out = append(out, d)
		}
	}
	return out
}

// machinePicker says which machine's programs show: its name and tags,
// and with more than one machine a dropdown of them all, the offline ones
// listed but not to be chosen.
func (p *page) machinePicker() {
	all := nui.PickList(p.Page, func(w *client.Workspace) []nui.Option {
		var out []nui.Option
		for _, d := range machines(w) {
			out = append(out, nui.MachineChoice(w, d))
		}
		return out
	})
	ui.Show(func() bool { return len(all.Get()) < 2 }, func() {
		ui.For(all, func(o nui.Option) string { return o.Value }, func(o nui.Option) {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(o.Label).Style(s.FontWeight(600), s.TextColor(nui.Tok().Text), s.SingleLine(true))
				for _, t := range o.Tags {
					if t != "" {
						nui.Chip("", t)
					}
				}
			})
		})
	}, func() {
		tall(p, nui.Dropdown(func() string { return p.at.Get().dev.ID }, all, nui.DropdownOpts{}, pickedMachine(p.App).Set)).Style(s.MaxWidth(360), s.Gap(8)).
			Label(func() string { return nui.MachineName(p.at.Get().dev.Name) })
	})
}
