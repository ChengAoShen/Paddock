package newmenu

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// How a new agent runs by default, and the row that edits it (the menu's
// forms and the Graph's draft editor).

// preferred is the order a new agent's program is picked in, among those
// installed.
var preferred = []string{"claude", "codex", "antigravity", "opencode", "kimi"}

// agentEfforts are the reasoning efforts the programs take.
var agentEfforts = map[string][]string{
	"claude":   {"low", "medium", "high"},
	"codex":    {"minimal", "low", "medium", "high"},
	"opencode": {"low", "medium", "high"},
}

func programOf(w *client.Workspace, id string) *client.Program {
	if w == nil {
		return nil
	}
	for i := range w.Programs {
		if w.Programs[i].ID == id {
			return &w.Programs[i]
		}
	}
	return nil
}

// Installed are the agent programs installed, once each.
func Installed(w *client.Workspace) []client.Program {
	var out []client.Program
	if w == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, p := range w.Programs {
		if p.Installed && !seen[p.ID] {
			seen[p.ID] = true
			out = append(out, p)
		}
	}
	return out
}

// firstProgram is the program a new agent gets with none given: the
// preferred one installed, else the first installed.
func firstProgram(w *client.Workspace) string {
	progs := Installed(w)
	for _, id := range preferred {
		for _, p := range progs {
			if p.ID == id {
				return id
			}
		}
	}
	if len(progs) == 0 {
		return ""
	}
	return progs[0].ID
}

// fromDefaults is a member as the program's defaults have it (the Agent
// programs page); its mode one of Paddock's.
func fromDefaults(w *client.Workspace, role, program string) client.Member {
	d := w.Defaults[program]
	m := client.Member{Role: client.Role(role), Program: program, Model: d.Model, Device: d.Device, Mode: nui.EffectiveMode(w, program, d.Mode),
		Effort: d.Effort, Direct: d.Direct}
	if p := programOf(w, program); p != nil {
		if m.Model == "" {
			m.Model = p.Model
		}
		if m.Device == "" {
			m.Device = p.Device
		}
	}
	return m
}

// DefaultMember is a worker of program as its defaults have it; with none
// installed (or none given) the preferred program installed (Claude Code
// first), not the first in the Hub's list order.
func DefaultMember(w *client.Workspace, program string) client.Member {
	if programOf(w, program) == nil {
		program = firstProgram(w)
	}
	return fromDefaults(w, "worker", program)
}

// MemberRow edits one agent: its program and model (the seat picker every
// place shares), mode, effort and machine.
func MemberRow(c *ui.Context, p *nui.Page, w *client.Workspace, m *client.Member) {
	var devOpts []nui.Option
	for _, d := range w.Devices {
		if d.Kind == "phone" {
			continue
		}
		o := nui.MachineOption(w, d.Name)
		if !d.Online {
			o.Hint = nui.T("offline")
		}
		devOpts = append(devOpts, o)
	}
	name, icon := "", ""
	if pr := programOf(w, m.Program); pr != nil {
		name, icon = pr.Name, pr.Icon
	}
	ui.Column(c).Gap(6).MinWidth(0).Children(func() {
		ui.Row(c).MinWidth(0).Children(func() {
			ch := nui.SeatPicker(c, p, nui.Seat{Step: true, Agent: client.Agent{Program: m.Program, ProgramName: name,
				Icon: icon, Model: m.Model, Device: m.Device, Direct: m.Direct}}, nui.SeatOpts{Fill: true})
			if ch.Action != nui.SeatWrite {
				return
			}
			if ch.Program != m.Program {
				// The mode chosen stays, as far as the program takes it.
				role, mode := m.Role, m.Mode
				*m = fromDefaults(w, string(role), ch.Program)
				m.Role, m.Mode = role, nui.EffectiveMode(w, ch.Program, mode)
			}
			if ch.Model != "" {
				m.Model = ch.Model
			}
		})
		ui.Row(c).Gap(8).MinWidth(0).Children(func() {
			ui.Row(c.Key("mode")).Grow(1).Basis(0).MinWidth(0).Children(func() {
				nui.ModePicker(c, w, m.Program, &m.Mode, nui.ModePickOpts{})
			})
			if efforts, ok := agentEfforts[m.Program]; ok {
				opts := []nui.Option{{Value: "", Label: nui.T("Effort")}}
				for _, e := range efforts {
					opts = append(opts, nui.Option{Value: e, Label: nui.T(e)})
				}
				nui.Dropdown(c.Key("effort"), &m.Effort, opts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Effort"), Width: 100}).
					Shrink(0).Tooltip(nui.T("Reasoning effort"))
			}
			nui.Dropdown(c.Key("device"), &m.Device, devOpts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Machine")}).
				Grow(1).Basis(0).Tooltip(nui.T("Machine"))
		})
	})
}
