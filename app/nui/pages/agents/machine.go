package agents

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The machine the Agent programs page shows: one layout, the programs of
// one machine of the network, chosen at the top right (the first row on a
// phone). The Hub's are the workspace's Programs; another machine's are
// built from what it reports, so Install and Update act on it.

// chosenMachine is the machine picked in each app, kept for its run.
type machineChoice struct{ id string }

func machineChoiceOf(a *nui.App) *machineChoice {
	return nui.StateOf[machineChoice](a, "agents.machine", nil)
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
func shownMachine(app *nui.App, ms []client.Device) (client.Device, bool) {
	if i := slices.IndexFunc(ms, func(d client.Device) bool { return d.ID == machineChoiceOf(app).id && d.Online }); i >= 0 {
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

// machineTags are the grey tags beside a machine's name.
func machineTags(c *ui.Context, w *client.Workspace, d client.Device) { nui.MachineTags(c, w, d) }

// machinePicker says which machine's programs show: its name and tags,
// and with more than one machine a dropdown of them all, the offline ones
// listed but not to be chosen.
func machinePicker(c *ui.Context, app *nui.App, ms []client.Device, cur client.Device) {
	k := nui.Tok(c)
	dot := func(d client.Device) {
		col := k.Text3
		if d.Online {
			col = k.Green
		}
		nui.Dot(c, col, 7)
	}
	if len(ms) < 2 {
		ui.Row(c.Key("machine")).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, nui.MachineName(cur.Name)).FontWeight(600).TextColor(k.Text).SingleLine()
			machineTags(c, app.Workspace(), cur)
		})
		return
	}
	chosen := cur.ID
	sel := ui.SelectBase(c.Key("machine"), &chosen)
	trig := nui.Frost(c, sel.Trigger.Height(32).Padding(0, 10, 0, 12).Gap(8).Radius(nui.RBtn).Shrink(0).MaxWidth(360))
	if sel.Open() {
		trig.BorderColor(k.AccentLine)
	} else if trig.Hovered() {
		trig.Shadow(0, 0, 0, 3, k.AccentGlow)
	}
	trig.Label(nui.MachineName(cur.Name)).Children(func() {
		dot(cur)
		ui.Text(c, nui.MachineName(cur.Name)).TextColor(k.Text).SingleLine().Shrink(1)
		machineTags(c, app.Workspace(), cur)
		nui.Icon(c, "chevron.down", 12).TextColor(k.Text3)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Padding(6).Gap(1).MinWidth(220).MaxWidth(400).MaxHeight(420)
		nui.MenuGlass(c, panel)
		nui.Scroll(c).Shrink(1).Children(func() {
			for _, d := range ms {
				it := sel.Item(d.ID).MinHeight(32).Padding(0, 10, 0, 6).Gap(8).Radius(nui.RBtn).Disabled(!d.Online)
				if it.Highlighted() && d.Online {
					it.Background(k.Hover)
				}
				it.Children(func() {
					ui.Box(c).Width(16).Shrink(0).Center().TextColor(k.AccentInk).Children(func() {
						if d.ID == cur.ID {
							nui.Icon(c, "check", 13)
						}
					})
					dot(d)
					t := ui.Text(c, nui.MachineName(d.Name)).FontSize(nui.FS).SingleLine()
					if d.Online {
						t.TextColor(k.Text)
					} else {
						t.TextColor(k.Text3)
					}
					if d.ID == cur.ID {
						t.FontWeight(600)
					}
					machineTags(c, app.Workspace(), d)
					if !d.Online {
						nui.Faint(c, nui.T("Offline")).SingleLine()
					}
				})
			}
		})
	})
	if chosen != cur.ID {
		machineChoiceOf(app).id = chosen
		sel.Trigger.SetChanged()
	}
}
