package plan

import (
	"cmp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// 交给谁: a plan goes to a new agent each time, or to an agent that is
// there (an existing conversation: firing sends it the work, bringing it
// back if archived, resuming it if stopped; never a new agent instead).
// The agent is picked as the sidebar has it: project → task → member.

const (
	toNew      = "new"
	toExisting = "existing"
)

// target is the picker's state: which way, and the project and task the
// member is picked from.
type target struct {
	to            string
	project, task string
}

// newTarget is the picker for session ("" a new agent).
func newTarget(w *client.Workspace, session string) target {
	t := target{to: toNew}
	if session == "" {
		return t
	}
	t.to = toExisting
	if a := agentByID(w, session); a != nil {
		t.task = a.TaskID
		if tk := taskByID(w, a.TaskID); tk != nil {
			t.project = tk.ProjectID
		}
	}
	return t
}

func agentByID(w *client.Workspace, id string) *client.Agent {
	for i := range w.Agents {
		if w.Agents[i].ID == id {
			return &w.Agents[i]
		}
	}
	return nil
}

func taskByID(w *client.Workspace, id string) *client.Task {
	for i := range w.Tasks {
		if w.Tasks[i].ID == id {
			return &w.Tasks[i]
		}
	}
	return nil
}

// targetName is the agent a plan goes to, for its row: its name and
// logo; gone when the workspace no longer has it.
func targetName(w *client.Workspace, session string) (name, logo string, gone bool) {
	if session == "" {
		return "", "", false
	}
	a := agentByID(w, session)
	if a == nil {
		return "", "", true
	}
	return agentLabel(w, *a), a.Icon, false
}

// who is 交给谁 of a form: what is picked, and the agent saved ("" a new
// one).
type who struct {
	target
	session string
}

// whoFields are 交给谁: the choice, then (an agent that is there) the
// project, task and member.
func (p *page) whoFields(get func() who, set func(who), off func() bool) {
	// change sets part of it: what is under a choice is chosen again.
	change := func(fn func(x *who)) {
		x := get()
		fn(&x)
		set(x)
	}
	nui.SectLabel(nui.T("Who does it"))
	p.seg()(func() string { return get().to }, nui.Opts(toNew, nui.T("A new agent"), toExisting, nui.T("An agent that is there")), func(v string) {
		change(func(x *who) { x.to, x.session = v, "" })
	}).Disabled(off)
	ui.Show(func() bool { return get().to == toExisting }, func() {
		nui.FieldRow(nui.T("Project"), func() {
			nui.Dropdown(func() string { return get().project }, func() []nui.Option {
				var out []nui.Option
				for _, pr := range p.Workspace().Projects {
					out = append(out, nui.Option{Value: pr.ID, Label: cmp.Or(pr.Name, pr.ID)})
				}
				return out
			}, nui.DropdownOpts{Placeholder: nui.T("Choose a project")}, func(v string) {
				change(func(x *who) { x.project, x.task, x.session = v, "", "" })
			}).Disabled(off)
		})
		nui.FieldRow(nui.T("Task"), func() {
			nui.Dropdown(func() string { return get().task }, func() []nui.Option {
				var out []nui.Option
				for _, tk := range p.Workspace().Tasks {
					if x := get().project; x == "" || tk.ProjectID == x {
						out = append(out, nui.Option{Value: tk.ID, Label: cmp.Or(tk.Title, tk.ID)})
					}
				}
				return out
			}, nui.DropdownOpts{Placeholder: nui.T("Choose a task")}, func(v string) {
				change(func(x *who) { x.task, x.session = v, "" })
			}).Disabled(off)
		})
		nui.FieldRow(nui.T("Agent"), func() {
			gone := func() bool { x := get().session; return x != "" && agentByID(p.Workspace(), x) == nil }
			ui.DynamicOn(gone, func(gone bool) {
				ph := nui.T("Choose an agent")
				if gone {
					ph = nui.T("The target agent no longer exists")
				}
				nui.Dropdown(func() string { return get().session }, func() []nui.Option {
					task := get().task
					return agentOptions(p.Workspace(), func(a client.Agent) bool { return task != "" && a.TaskID == task })
				}, nui.DropdownOpts{Placeholder: ph}, func(v string) { change(func(x *who) { x.session = v }) }).Disabled(off)
			})
		})
	})
}

// agentOptions are the agents that are there (not sub-agents) that fit.
func agentOptions(w *client.Workspace, fits func(client.Agent) bool) []nui.Option {
	var opts []nui.Option
	for _, a := range w.Agents {
		if a.Role != client.RoleSubagent && fits(a) {
			opts = append(opts, nui.Option{Value: a.ID, Label: agentLabel(w, a), Logo: a.Icon, Hint: a.ProgramName})
		}
	}
	return opts
}

// targetLine is an event's "→ name" (red when the agent is gone).
func targetLine(w *client.Workspace, session string) {
	if session == "" {
		return
	}
	name, logo, gone := targetName(w, session)
	k := nui.Tok()
	small := s.FontSize(nui.FSXs)
	ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		if gone {
			ui.Text(nui.T("The target agent no longer exists")).Style(small, s.TextColor(k.RedFG))
			return
		}
		ui.Text("→").Style(small, s.TextColor(k.Text2))
		if logo != "" {
			nui.Logo(logo, name, 12)
		}
		ui.Text(name).Style(small, s.TextColor(k.Text2), s.MaxLines(1))
	})
}

// seg is the segmented control here: across the width on a phone.
func (p *page) seg() func(func() string, []nui.Option, func(string)) ui.Element {
	if p.Phone {
		return kit.SegmentedFull[func() string]
	}
	return kit.Segmented[func() string]
}
