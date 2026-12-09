package newtask

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The agents' rows (MemberRow), the Agents step and a pipeline's stages.

// agentModes and agentEfforts are the modes and reasoning efforts the
// programs take (ui.tsx), English labels.
var agentModes = map[string][]nui.Option{
	"claude": nui.Opts("default", "Ask", "acceptEdits", "Accept edits", "plan", "Plan only", "bypassPermissions", "Bypass"),
	"codex":  nui.Opts("read-only", "Read only", "auto", "Auto", "full-access", "Full access"),
}

var agentEfforts = map[string][]string{
	"claude":   {"low", "medium", "high"},
	"codex":    {"minimal", "low", "medium", "high"},
	"opencode": {"low", "medium", "high"},
}

// narrow tells a layout too narrow for the four columns of a member row.
func narrow(c *ui.Context, p *nui.Page) bool {
	ww, _ := c.Size()
	return p.Phone || ww < 640
}

// memberRow edits one agent: its role (role builds the cell; nil leaves
// the column out, as in a stage), its program, model, mode, effort and
// device; remove (nil: none) takes it away. inset indents it under a
// stage's head; a row with neither role nor remove nor inset (the sheet
// that adds an agent) fills its width.
func memberRow(c *ui.Context, p *nui.Page, w *client.Workspace, m *client.Member, first bool, role func(), remove func(), inset bool) {
	k := nui.Tok(c)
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
	// The program and the model: the seat picker every place shares
	// (nui.SeatPicker), writing the step's fields. Another program starts
	// from its defaults, keeping the model when it runs it.
	seat := func() {
		ui.Row(c).MinWidth(0).Grow(1).ColumnSpan(2).Children(func() {
			ch := nui.SeatPicker(c, p, nui.Seat{Step: true, Agent: client.Agent{Program: m.Program, ProgramName: programName(w, m.Program),
				Icon: programIcon(w, m.Program), Model: m.Model, Device: m.Device, Direct: m.Direct}}, nui.SeatOpts{Fill: true})
			if ch.Action != nui.SeatWrite {
				return
			}
			if ch.Program != m.Program {
				role := m.Role
				*m = fromDefaults(w, string(role), ch.Program)
				m.Role = role
			}
			if ch.Model != "" {
				m.Model = ch.Model
			}
		})
	}
	extras := func() {
		ui.Row(c).Gap(8).MinWidth(0).Children(func() {
			if modes, ok := agentModes[m.Program]; ok {
				opts := []nui.Option{{Value: "", Label: nui.T("Default mode")}}
				for _, o := range modes {
					opts = append(opts, nui.Option{Value: o.Value, Label: nui.T(o.Label)})
				}
				nui.Dropdown(c.Key("mode"), &m.Mode, opts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Default mode")}).
					Grow(1).Tooltip(nui.T("Mode"))
			}
			if efforts, ok := agentEfforts[m.Program]; ok {
				opts := []nui.Option{{Value: "", Label: nui.T("Effort")}}
				for _, e := range efforts {
					opts = append(opts, nui.Option{Value: e, Label: nui.T(e)})
				}
				nui.Dropdown(c.Key("effort"), &m.Effort, opts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Effort"), Width: 100}).
					Shrink(0).Tooltip(nui.T("Reasoning effort"))
			}
			nui.Dropdown(c.Key("device"), &m.Device, devOpts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Machine")}).
				Grow(1).Tooltip(nui.T("Machine"))
		})
	}
	removeBtn := func() {
		if remove == nil {
			ui.Box(c).Size(28, 28)
			return
		}
		if nui.IconBtn(c, "xmark", nui.T("Remove"), 12).Size(28, 28).Clicked() {
			remove()
		}
	}
	box := ui.Column(c).Gap(6).Padding(8, 0)
	alone := role == nil && remove == nil && !inset
	if inset {
		box.Padding(4, 0, 4, 26)
	} else if role == nil {
		box.Padding(4, 0)
	} else if !first {
		box.BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline)
	}
	if narrow(c, p) {
		box.Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				if role != nil {
					role()
				}
				ui.Spacer(c)
				removeBtn()
			})
			seat()
			extras()
		})
		return
	}
	tracks := []ui.Track{ui.Fixed(116), ui.Fr(1), ui.Fr(1), ui.Fixed(28)}
	if role == nil {
		tracks = tracks[1:]
	}
	if alone {
		tracks = tracks[:len(tracks)-1]
	}
	box.Children(func() {
		ui.Grid(c).ColumnTracks(tracks...).GapX(8).GapY(6).AlignItems(ui.Center).Children(func() {
			if role != nil {
				ui.Row(c).Justify(ui.Start).Children(role)
			}
			seat()
			if !alone {
				removeBtn()
			}
			if role != nil {
				ui.Box(c)
			}
			ui.Column(c).ColumnSpan(2).MinWidth(0).Children(extras)
		})
	})
}

// roleChip is a role that is not chosen (.chip.nt-role).
func roleChip(c *ui.Context, s string) {
	k := nui.Tok(c)
	ui.Row(c).Height(24).Padding(0, 7).Radius(nui.RTag).Background(k.Well).Shrink(0).Children(func() {
		ui.Text(c, s).FontSize(nui.FSXs).FontWeight(500).TextColor(k.Text2).SingleLine()
	})
}

func agents(c *ui.Context, p *nui.Page, w *client.Workspace, f *form, kind string) {
	k := nui.Tok(c)
	team := f.team()
	canAdd := team != "" && team != kAdvised
	if !narrow(c, p) {
		ui.Grid(c).ColumnTracks(ui.Fixed(116), ui.Fr(1), ui.Fr(1), ui.Fixed(28)).GapX(8).PaddingBottom(4).
			BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
			nui.Faint(c, nui.T("Role"))
			nui.Faint(c, nui.T("Agent program"))
			nui.Faint(c, nui.T("Model"))
			ui.Box(c)
		})
	}
	ui.Column(c).Children(func() {
		for i := range f.members {
			i := i
			m := &f.members[i]
			role := func() {
				switch {
				case kind == kAdvised:
					roleChip(c, nui.T("Executor"))
				case kind == kReview && i == 0:
					roleChip(c, nui.T("Implementer"))
				case kind == kReview:
					roleChip(c, nui.T("Reviewer"))
				case kind == kGoal:
					roleChip(c, nui.T("Agent"))
				case kind == kWatch:
					roleChip(c, nui.T("Watcher"))
				case i == 0:
					roleChip(c, nui.T("lead"))
				case team == kVariants:
					roleChip(c, nui.T("Version {0}", i))
				default:
					r := string(m.Role)
					if nui.Dropdown(c, &r, nui.Opts("worker", nui.T("worker"), "reviewer", nui.T("reviewer")),
						nui.DropdownOpts{Field: true}).Grow(1).Tooltip(nui.T("Role")).Changed() {
						m.Role = client.Role(r)
					}
				}
			}
			var remove func()
			if canAdd && i > 0 {
				remove = func() { f.members = append(f.members[:i:i], f.members[i+1:]...) }
			}
			ui.Column(c.Key(fmt.Sprint("m", i))).Children(func() {
				memberRow(c, p, w, m, i == 0, role, remove, false)
			})
		}
		if kind == kAdvised {
			advisorRows(c, p, w, f)
		}
	})
	ui.Row(c).Wrap().Gap(8).MarginTop(8).Children(func() {
		if canAdd {
			label := nui.T("Add worker")
			if team == kVariants {
				label = nui.T("Add version")
			}
			if nui.Btn(c, label, "plus", nui.BtnDefault, nui.BtnSm).Clicked() {
				wf := f.workflow()
				if wf.Preset == nil && wf.Kind == kSolo {
					f.wfID = kLeadWorkers
				}
				if (kind == kSchedule || kind == kTrigger) && f.starts == kSolo {
					f.starts = kLeadWorkers
				}
				f.members = append(f.members, fromDefaults(w, "worker", nth(w, len(f.members))))
			}
		}
		ui.Spacer(c)
		saveAs(c, f, len(f.members) == 0)
	})
	if isTeam(kind) && kind != kAdvised {
		addAdvisor(c, p, w, f)
	}
	if isTeam(kind) {
		reviewWhenDone(c, p, w, f) // review.go
	}
}

func stagesView(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	k := nui.Tok(c)
	for i := range f.stages {
		i := i
		s := &f.stages[i]
		col := ui.Column(c.Key(fmt.Sprint("s", i))).Gap(2).Padding(10, 0)
		if i > 0 {
			col.BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline)
		} else {
			col.PaddingTop(2)
		}
		col.Children(func() {
			ui.Row(c).Gap(6).Children(func() {
				ui.Box(c).Size(20, 20).Radius(6).Background(k.Well).Center().Shrink(0).Children(func() {
					ui.Text(c, fmt.Sprint(i+1)).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text2)
				})
				nui.TextBox(c, &s.Name, nui.T("Stage {0}", i+1)).Width(180)
				ui.Spacer(c)
				if nui.IconBtn(c, "chevron.up", nui.T("Move up"), 12).Disabled(i == 0).Clicked() {
					f.stages[i], f.stages[i-1] = f.stages[i-1], f.stages[i]
				}
				if nui.IconBtn(c, "chevron.down", nui.T("Move down"), 12).Disabled(i == len(f.stages)-1).Clicked() {
					f.stages[i], f.stages[i+1] = f.stages[i+1], f.stages[i]
				}
				if nui.IconBtn(c, "trash", nui.T("Remove stage"), 12).Disabled(len(f.stages) <= 1).Clicked() {
					f.stages = append(f.stages[:i:i], f.stages[i+1:]...)
				}
			})
			if i >= len(f.stages) || &f.stages[i] != s {
				return // moved or removed this frame
			}
			for j := range s.Members {
				j := j
				var remove func()
				if len(s.Members) > 1 {
					remove = func() { s.Members = append(s.Members[:j:j], s.Members[j+1:]...) }
				}
				ui.Column(c.Key(fmt.Sprint("m", j))).Children(func() {
					memberRow(c, p, w, &s.Members[j], j == 0, nil, remove, true)
				})
			}
			ui.Row(c).Children(func() {
				if nui.Btn(c, nui.T("Add agent"), "plus", nui.BtnGhost, nui.BtnSm).Clicked() {
					s.Members = append(s.Members, fromDefaults(w, "worker", nth(w, len(s.Members))))
				}
			})
		})
	}
	ui.Row(c).Wrap().Gap(8).Children(func() {
		if nui.Btn(c, nui.T("Add stage"), "plus", nui.BtnDefault, nui.BtnSm).Clicked() {
			f.stages = append(f.stages, stage{Name: nui.T("Stage {0}", len(f.stages)+1),
				Members: []client.Member{fromDefaults(w, "worker", nth(w, 0))}})
		}
		ui.Spacer(c)
		saveAs(c, f, len(f.stages) == 0)
	})
}

func programName(w *client.Workspace, id string) string {
	if p := programOf(w, id); p != nil {
		return p.Name
	}
	return ""
}

func programIcon(w *client.Workspace, id string) string {
	if p := programOf(w, id); p != nil {
		return p.Icon
	}
	return ""
}
