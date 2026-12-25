package newmenu

import (
	s "github.com/egoist/mygo/style"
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

// MemberRow edits one agent, m (followed): its program and model (the seat
// picker every place shares), mode, effort and machine; set gets it changed.
func MemberRow(p *nui.Page, m func() client.Member, set func(client.Member)) {
	ui.Column().Style(s.Gap(6), s.MinWidth(0)).Children(func() {
		seatRow(p, m, set)
		runRow(p, m, set)
	})
}

func editMember(m func() client.Member, set func(client.Member), fn func(m *client.Member)) {
	v := m()
	fn(&v)
	set(v)
}

// seatRow is an agent's program and model.
func seatRow(p *nui.Page, m func() client.Member, set func(client.Member)) {
	seat := func() nui.Seat {
		m := m()
		a := client.Agent{Program: m.Program, Model: m.Model, Device: m.Device, Direct: m.Direct}
		if pr := programOf(p.Workspace(), m.Program); pr != nil {
			a.ProgramName, a.Icon = pr.Name, pr.Icon
		}
		return nui.Seat{Step: true, Agent: a}
	}
	ui.Row().Style(s.MinWidth(0)).Children(func() {
		nui.SeatPicker(p, seat, nui.SeatOpts{Fill: true}, func(ch nui.SeatChange) {
			if ch.Action != nui.SeatWrite {
				return
			}
			editMember(m, set, func(m *client.Member) {
				if ch.Program != m.Program {
					// The mode chosen stays, as far as the program takes it.
					w, role, mode := p.Workspace(), m.Role, m.Mode
					*m = fromDefaults(w, string(role), ch.Program)
					m.Role, m.Mode = role, nui.EffectiveMode(w, ch.Program, mode)
				}
				if ch.Model != "" {
					m.Model = ch.Model
				}
			})
		})
	})
}

// runRow is how an agent runs: its mode, effort and machine.
func runRow(p *nui.Page, m func() client.Member, set func(client.Member)) {
	edit := func(fn func(m *client.Member)) { editMember(m, set, fn) }
	devices := func() []nui.Option {
		w := p.Workspace()
		if w == nil {
			return nil
		}
		var out []nui.Option
		for _, d := range w.Devices {
			if d.Kind == "phone" {
				continue
			}
			o := nui.MachineOption(w, d.Name)
			if !d.Online {
				o.Hint = nui.T("offline")
			}
			out = append(out, o)
		}
		return out
	}
	efforts := func() []nui.Option {
		opts := []nui.Option{{Value: "", Label: nui.T("Effort")}}
		for _, e := range agentEfforts[m().Program] {
			opts = append(opts, nui.Option{Value: e, Label: nui.T(e)})
		}
		return opts
	}
	ui.Row().Style(s.Gap(8), s.MinWidth(0)).Children(func() {
		ui.Row().Style(s.Grow(1.5), s.Basis(0), s.MinWidth(0)).Children(func() {
			nui.ModePicker(p, func() string { return m().Program }, func() string { return m().Mode }, nui.ModePickOpts{}, func(id string) {
				edit(func(m *client.Member) { m.Mode = id })
			})
		})
		ui.Show(func() bool { return len(agentEfforts[m().Program]) > 0 }, func() {
			nui.Dropdown(func() string { return m().Effort }, efforts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Effort"), Width: 76}, func(v string) {
				edit(func(m *client.Member) { m.Effort = v })
			}).Style(s.NoShrink(true)).Tooltip(nui.T("Reasoning effort"))
		})
		nui.Dropdown(func() string { return m().Device }, devices, nui.DropdownOpts{Field: true, Placeholder: nui.T("Machine")}, func(v string) {
			edit(func(m *client.Member) { m.Device = v })
		}).Style(s.Grow(1), s.Basis(0)).Tooltip(nui.T("Machine"))
	})
}
