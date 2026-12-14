package plan

import (
	"cmp"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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
func newTarget(w *client.Workspace, session string) *target {
	t := &target{to: toNew}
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

// whoFields are 交给谁: the choice, then (an agent that is there) the
// project, task and member. *session is what is saved ("" a new agent).
func whoFields(c *ui.Context, p *nui.Page, w *client.Workspace, t *target, session *string) {
	nui.SectLabel(c, nui.T("Who does it"))
	was := t.to
	segOf(p)(c.Key("to"), &t.to, nui.Opts(toNew, nui.T("A new agent"), toExisting, nui.T("An agent that is there")))
	if t.to == toNew {
		if was != toNew {
			*session = ""
		}
		return
	}
	var projects []nui.Option
	for _, pr := range w.Projects {
		projects = append(projects, nui.Option{Value: pr.ID, Label: cmp.Or(pr.Name, pr.ID)})
	}
	nui.FieldRow(c, nui.T("Project"), func() {
		pr := t.project
		nui.Dropdown(c.Key("tproject"), &pr, projects, nui.DropdownOpts{Placeholder: nui.T("Choose a project")})
		if pr != t.project {
			t.project, t.task, *session = pr, "", ""
		}
	})
	var tasks []nui.Option
	for _, tk := range w.Tasks {
		if t.project == "" || tk.ProjectID == t.project {
			tasks = append(tasks, nui.Option{Value: tk.ID, Label: cmp.Or(tk.Title, tk.ID)})
		}
	}
	nui.FieldRow(c, nui.T("Task"), func() {
		tk := t.task
		nui.Dropdown(c.Key("ttask"), &tk, tasks, nui.DropdownOpts{Placeholder: nui.T("Choose a task")})
		if tk != t.task {
			t.task, *session = tk, ""
		}
	})
	var members []nui.Option
	for _, a := range w.Agents {
		if a.Role == client.RoleSubagent || a.TaskID != t.task || t.task == "" {
			continue
		}
		members = append(members, nui.Option{Value: a.ID, Label: agentLabel(w, a), Logo: a.Icon, Hint: a.ProgramName})
	}
	nui.FieldRow(c, nui.T("Member"), func() {
		ph := nui.T("Choose a member")
		if *session != "" && agentByID(w, *session) == nil {
			ph = nui.T("The target agent no longer exists")
		}
		nui.Dropdown(c.Key("tmember"), session, members, nui.DropdownOpts{Placeholder: ph})
	})
}

// targetLine is a plan row's "→ name" (red when the agent is gone).
func targetLine(c *ui.Context, w *client.Workspace, session string) {
	name, logo, gone := targetName(w, session)
	if session == "" {
		return
	}
	k := nui.Tok(c)
	ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
		if gone {
			ui.Text(c, nui.T("The target agent no longer exists")).FontSize(nui.FSXs).TextColor(k.RedFG)
			return
		}
		ui.Text(c, "→").FontSize(nui.FSXs).TextColor(k.Text2)
		if logo != "" {
			nui.Logo(c, logo, name, 12)
		}
		ui.Text(c, name).FontSize(nui.FSXs).TextColor(k.Text2).MaxLines(1)
	})
}

// target makes a new plan's drawer go to session: the rule's and the
// event's 交给谁 (project, task, member) picked.
func (d *drawer) target(w *client.Workspace, session string) {
	t := newTarget(w, session)
	d.rule.who, d.rule.where, d.rule.r.Where.Place = t, "place", session
	ev := newTarget(w, session)
	d.ev.who, d.ev.event.SessionID = ev, session
	if t.project != "" {
		d.ev.event.ProjectID = t.project
	}
}
