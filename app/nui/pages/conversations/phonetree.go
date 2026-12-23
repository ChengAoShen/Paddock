package conversations

import (
	"cmp"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The phone's Conversations tab (SPEC §9): grouped as the computer's
// sidebar is, project → task → member (the Secretary Bot is pinned above
// the inbox, conversations.go).
// A search, a filter or Archived shows the flat list instead.

// treeTask is a task in the phone's tree: its lead and its members.
type treeTask struct {
	task    client.Task
	lead    *client.Agent
	members []client.Agent
}

// treeProject is a project and its tasks, newest first.
type treeProject struct {
	id, name string
	tasks    []treeTask
	mark     string // the folder is gone or away (nui.ProjectMark)
}

// phoneTree groups the workspace's live conversations by project and task:
// a task's lead opens the task; its members (no sub-agent of a program,
// no hand-off history) hang under it. Projects keep the workspace's order;
// a task with no project goes under "Other".
func phoneTree(w *client.Workspace) []treeProject {
	byTask := map[string][]client.Agent{}
	for _, a := range w.Agents {
		if a.TaskID == "" || nui.IsHistory(a) || nui.InProgram(a) || a.Role == client.RoleSecretary {
			continue
		}
		byTask[a.TaskID] = append(byTask[a.TaskID], a)
	}
	var out []treeProject
	index := map[string]int{}
	add := func(id, name string) int {
		if i, ok := index[id]; ok {
			return i
		}
		index[id] = len(out)
		out = append(out, treeProject{id: id, name: name})
		return len(out) - 1
	}
	for _, pr := range w.Projects {
		out[add(pr.ID, pr.Name)].mark = nui.ProjectMark(pr)
	}
	for _, t := range nui.SortTasks(w) {
		agents := byTask[t.ID]
		if len(agents) == 0 {
			continue
		}
		tt := treeTask{task: t}
		for i := range agents {
			if agents[i].ID == t.Lead && tt.lead == nil {
				tt.lead = &agents[i]
				continue
			}
			tt.members = append(tt.members, agents[i])
		}
		if tt.lead == nil {
			tt.lead, tt.members = &tt.members[0], tt.members[1:]
		}
		i, ok := index[t.ProjectID]
		if !ok {
			i = add("", nui.T("Other"))
		}
		out[i].tasks = append(out[i].tasks, tt)
	}
	kept := out[:0]
	for _, p := range out {
		if len(p.tasks) > 0 {
			kept = append(kept, p)
		}
	}
	return kept
}

// phoneTreeView draws the tree: a small head per project and a card of its
// tasks, each task's members indented under it.
func phoneTreeView(c *ui.Context, p *nui.Page, w *client.Workspace) {
	k := nui.Tok(c)
	tree := phoneTree(w)
	if len(tree) == 0 {
		nui.Empty(c, nui.T("No conversations yet"), func() {
			ui.Text(c, nui.T("Start agents in a project, or import past conversations")).
				TextColor(k.Text2).TextAlign(ui.Center).Wrap().MaxWidth(420)
		})
		return
	}
	for _, pr := range tree {
		ui.Row(c.Key("proj:"+pr.id)).Gap(6).AlignItems(ui.Center).Padding(10, 4, 0, 4).Children(func() {
			nui.Icon(c, "folder", 15).TextColor(k.Text3)
			ui.Text(c, pr.name).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text3).SingleLine().Shrink(1)
			if pr.mark != "" {
				nui.Pill(c, pr.mark, nui.ToneWarn)
			}
		})
		nui.Card(c.Key("card:" + pr.id)).Children(func() {
			for _, t := range pr.tasks {
				taskRow(c, p, w, t)
				for _, m := range t.members {
					memberRow(c, p, w, m)
				}
			}
		})
	}
}

// taskRow is a task: its lead's program, its title, how many members (or
// that it is one conversation), and how it is doing; a tap opens the lead.
func taskRow(c *ui.Context, p *nui.Page, w *client.Workspace, t treeTask) {
	k := nui.Tok(c)
	lead := *t.lead
	title := cmp.Or(t.task.Title, nui.RoleName(lead))
	b := ui.ButtonBase(c.Key("task:"+t.task.ID)).MinHeight(56).Padding(8, 14).Gap(12).Justify(ui.Start).
		BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Label(title)
	b.PopoverMenu(p.App.NodeMenu(nui.NodeOfAgent(w, lead)), nui.ContextLook(c))
	b.Children(func() {
		nui.Mark(c, lead.Icon, lead.ProgramName, 28)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(k.Text).SingleLine()
			sub := nui.T("One conversation")
			if n := len(t.members); n > 0 {
				sub = nui.T("{0} members", n+1)
			}
			ui.Text(c, sub).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
		})
		treeTrail(c, p, w, lead)
	})
	if b.Clicked() && !nui.Beside(p.App, b, lead.ID) {
		p.Go("/session/" + lead.ID)
	}
}

// memberRow is a member under its task, indented, a tap opening it.
func memberRow(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Agent) {
	k := nui.Tok(c)
	name := nui.RoleName(a)
	b := ui.ButtonBase(c.Key("member:"+a.ID)).MinHeight(44).Padding(6, 14, 6, 54).Gap(10).Justify(ui.Start).
		BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Label(name)
	b.PopoverMenu(p.App.NodeMenu(nui.NodeOfAgent(w, a)), nui.ContextLook(c))
	b.Children(func() {
		nui.Mark(c, a.Icon, a.ProgramName, 20)
		ui.Text(c, name).FontSize(14).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
		treeTrail(c, p, w, a)
	})
	if b.Clicked() && !nui.Beside(p.App, b, a.ID) {
		p.Go("/session/" + a.ID)
	}
}

// treeTrail is a row's end: how many wait for the person, else its mark.
func treeTrail(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Agent) {
	if n := len(client.AttentionForSession(w, a.ID)); n > 0 {
		nui.Badge(c, n, 20).Tooltip(nui.T("Needs your attention · {0}", n))
		return
	}
	p.App.AgentMark(c, a, 8)
}
