package session

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/addagent"
)

// treeView is the column's view, one choice for every session while the app
// runs: "team" (this conversation's tree) or "project" (every agent of its
// project, by team).
var treeView = "team"

// projectGroup is one team (or one solo agent) of a project: its task and
// its tree under the lead.
type projectGroup struct {
	task client.Task
	rows []treeRow
}

// projectGroups are the agents of project pid by task, the task of d first;
// each task's tree starts at the agents that have no parent in it. Sub-agents
// stay out: they are their parents' own.
func projectGroups(d *client.SessionDetail, w *client.Workspace, pid string) []projectGroup {
	var out []projectGroup
	for _, t := range w.Tasks {
		if t.ProjectID != pid {
			continue
		}
		var in []client.Agent
		ids := map[string]bool{}
		for _, a := range w.Agents {
			if a.TaskID == t.ID && a.Role != client.RoleSubagent {
				in = append(in, a)
				ids[a.ID] = true
			}
		}
		if len(in) == 0 {
			continue
		}
		g := projectGroup{task: t}
		seen := map[string]bool{}
		var walk func(a client.Agent, depth int)
		walk = func(a client.Agent, depth int) {
			if seen[a.ID] {
				return
			}
			seen[a.ID] = true
			g.rows = append(g.rows, treeRow{a, depth})
			for _, k := range in {
				if up(k) == a.ID && k.ID != a.ID && !isAdvisor(k) {
					walk(k, depth+1)
				}
			}
		}
		for _, a := range in {
			if !ids[up(a)] && !isAdvisor(a) {
				walk(a, 0)
			}
		}
		for _, a := range in {
			walk(a, 0) // a cycle with no root
		}
		if t.ID == d.Agent.TaskID {
			out = append([]projectGroup{g}, out...)
		} else {
			out = append(out, g)
		}
	}
	return out
}

// up is an agent's parent in the tree: the agent that started it, or the
// session it was forked from.
func up(a client.Agent) string {
	if a.ParentID != "" {
		return a.ParentID
	}
	return a.Origin
}

// isHistory is a conversation that handed its work to another: the
// history of the one that took it over (its hand-off line), not a row of
// the tree.
func isHistory(a client.Agent) bool {
	return a.Role == client.RoleHistory || a.HandedTo != ""
}

func findAgent(all []client.Agent, id string) (client.Agent, bool) {
	for _, a := range all {
		if a.ID == id {
			return a, true
		}
	}
	return client.Agent{}, false
}

// treeRow is a row of the tree: an agent and its depth.
type treeRow struct {
	a     client.Agent
	depth int
}

// treeRows is this agent's tree: up to its root, then everything under
// it, forks nested under the session they were forked from.
func treeRows(d *client.SessionDetail, w *client.Workspace) []treeRow {
	all := d.Team
	if w != nil && len(w.Agents) > 0 {
		all = w.Agents
	}
	if len(all) == 0 {
		all = []client.Agent{d.Agent}
	}
	// The teammates a team was set up with and its lead has not started
	// yet stand under the lead, dimmed.
	all = append(slices.Clone(all), client.PlannedAgents(w)...)
	root, ok := findAgent(all, d.Agent.ID)
	if !ok {
		root = d.Agent
	}
	for i := 0; i < 20 && up(root) != ""; i++ {
		p, ok := findAgent(all, up(root))
		if !ok || isHistory(p) {
			break // a conversation handed off is history, not a lead above
		}
		root = p
	}
	var rows []treeRow
	seen := map[string]bool{}
	var walk func(a client.Agent, depth int)
	walk = func(a client.Agent, depth int) {
		if seen[a.ID] {
			return
		}
		seen[a.ID] = true
		rows = append(rows, treeRow{a, depth})
		for _, k := range all {
			if up(k) == a.ID && k.ID != a.ID && !isAdvisor(k) && !isHistory(k) {
				walk(k, depth+1)
			}
		}
	}
	walk(root, 0)
	// The team's advisor stands beside the lead, not under it.
	for _, k := range all {
		if isAdvisor(k) && seen[up(k)] && !seen[k.ID] {
			seen[k.ID] = true
			rows = append(rows, treeRow{k, 0})
		}
	}
	return rows
}

// tree is the agent tree column (session.tsx TeamTree): this agent's tree
// and its plan, the checked items struck through.
func tree(c *ui.Context, p *nui.Page, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	all := d.Team
	if w != nil && len(w.Agents) > 0 {
		all = w.Agents
	}
	// A session of a project can show the project's agents too.
	byProject := d.Task.ProjectID != "" && w != nil
	project := byProject && treeView == "project"
	if byProject {
		ui.Row(c).Padding(0, 0, 8, 0).Children(func() {
			nui.Seg(c, &treeView, nui.Opts("team", nui.T("Team"), "project", nui.T("Project"))).Grow(1)
		})
	}
	label := nui.T("This agent tree")
	if project {
		label = nui.T("Agents in this project")
	}
	nui.SectLabel(c, label).Padding(0, 6, 4, 6)
	nui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Gap(6).Children(func() {
			if project {
				projectView(c, p, d, w, all)
				return
			}
			askAdv := canAskAdvisor(p, d, w)
			for _, r := range treeRows(d, w) {
				treeAgentRow(c.Key(r.a.ID), p, d, all, r)
				if isAdvisor(r.a) && askAdv {
					if nui.Btn(c.Key(r.a.ID+"/ask"), nui.T("Ask the advisor…"), "bubble", nui.BtnGhost, nui.BtnSm).Justify(ui.Start).
						Tooltip(nui.T("Its answer shows in this conversation")).Clicked() {
						openAskAdvisor(stateOf(d.Agent.ID))
					}
				}
			}
			if len(d.Plan) > 0 {
				nui.SectLabel(c, nui.T("Plan")).Padding(10, 6, 2, 6)
				for i, e := range d.Plan {
					ui.Row(c.Key(i)).Gap(6).AlignItems(ui.Start).Padding(0, 6).Children(func() {
						icon, col := "circle", k.Text3
						switch e.Status {
						case "completed":
							icon, col = "check", k.GreenFG
						case "in_progress":
							icon, col = "chevron.right", k.AccentInk
						}
						ui.Box(c).Width(14).Shrink(0).PaddingTop(3).TextColor(col).Children(func() { nui.Icon(c, icon, 12) })
						t := ui.Text(c, e.Content).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0)
						if e.Status == "completed" {
							t.TextColor(k.Text3).Strikethrough()
						}
					})
				}
			}
		})
	})
	if nui.Can(w, "full") {
		if nui.Btn(c, nui.T("Add an agent…"), "plus", nui.BtnDefault, nui.BtnSm).Justify(ui.Center).MarginTop(8).Shrink(0).
			Tooltip(nui.T("Add another agent under the lead")).Clicked() {
			addagent.Open(w, d.Agent.ID)
		}
	}
	if canAddAdvisor(p, d, w) {
		if nui.Btn(c, nui.T("Add an advisor…"), "plus", nui.BtnDefault, nui.BtnSm).Justify(ui.Center).MarginTop(6).Shrink(0).
			Tooltip(nui.T("A strong model the team's agents can consult")).Clicked() {
			addAdvisor(p, d, w)
		}
	}
}

// projectView lists the project's teams, each with its tree under its lead,
// and its agents alone as single rows.
func projectView(c *ui.Context, p *nui.Page, d *client.SessionDetail, w *client.Workspace, all []client.Agent) {
	groups := projectGroups(d, w, d.Task.ProjectID)
	for _, g := range groups {
		ui.Column(c.Key(g.task.ID)).Gap(6).Children(func() {
			if len(g.rows) > 1 {
				nui.SectLabel(c, nui.MidTrunc(g.task.Title, 40)).Padding(6, 6, 0, 6).Tooltip(g.task.Title)
			}
			for _, r := range g.rows {
				treeAgentRow(c.Key(r.a.ID), p, d, all, r)
			}
		})
	}
	if len(groups) == 0 {
		nui.Faint(c, nui.T("No agents in this project yet.")).Padding(0, 6)
	}
}

func treeAgentRow(c *ui.Context, p *nui.Page, d *client.SessionDetail, all []client.Agent, r treeRow) {
	k := nui.Tok(c)
	a := r.a
	sub := a.Role == client.RoleSubagent
	label := nui.RoleName(a) + " · " + a.ProgramName
	if sub {
		label = a.Name
	}
	if isAdvisor(a) {
		model := a.Model
		if model == "" {
			model = a.ProgramName
		}
		label = nui.T("Advisor · {0}", nui.MidTrunc(model, 28))
	}
	if a.Origin != "" {
		label = "⑂ " + label
	}
	note := ""
	switch {
	case a.ID == d.Agent.ID:
		note = nui.T("Current conversation")
	case a.Origin != "":
		o, _ := findAgent(all, a.Origin)
		name := a.Origin
		if o.ID != "" {
			name = nui.RoleName(o)
		}
		note = nui.T("Forked from {0}", name)
	case sub:
		note = nui.T("Sub-agent") + " · " + nui.StatusText(a.Status)
	case a.Activity != "":
		note = nui.ShortPaths(a.Activity)
	default:
		note = nui.StatusText(a.Status)
	}
	if a.SplitAt != "" {
		par, _ := findAgent(all, a.ParentID)
		note = "✂ " + nui.T("Split from {0}", par.Name)
	}
	if a.Planned {
		// A placeholder: no session to open, and dimmed.
		label = nui.RoleName(a) + " · " + a.ProgramName
		note = nui.T(client.NotStartedYet)
		ui.Row(c).MarginLeft(float32(r.depth)*16).Opacity(.55).Tooltip(note).Label(label+" · "+note).MinHeight(44).Padding(6, 8).Gap(8).
			Radius(10).BorderStyle(ui.BorderDashed).Border(1, k.Hairline).Children(func() {
			nui.Mark(c, a.Icon, a.ProgramName, 22)
			ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() {
				ui.Text(c, label).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine()
				ui.Text(c, note).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
			})
			ui.Text(c, nui.T("Planned")).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
		})
		return
	}
	on := a.ID == d.Agent.ID
	b := ui.ButtonBase(c).MinHeight(44).Padding(6, 8).Gap(8).Radius(10).MarginLeft(float32(r.depth) * 16).Justify(ui.Start).Label(label)
	if on {
		b.Background(k.AccentSoft)
	} else if b.Hovered() {
		b.Background(k.Hover)
	}
	// A right-click opens the menu the sidebar's row opens.
	b.PopoverMenu(p.App.NodeMenu(nui.NodeOfAgent(p.App.Workspace(), a)), nui.ContextLook(c))
	if b.Clicked() {
		to := a.ID
		if sub && a.ParentID != "" {
			to = a.ParentID
		}
		if to != d.Agent.ID {
			p.Replace("/session/" + to)
		}
	}
	b.Tooltip(a.Activity).Children(func() {
		nui.Mark(c, a.Icon, a.ProgramName, 22)
		ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() {
			ui.Text(c, label).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine()
			ui.Text(c, note).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
		})
		col := nui.StatusColor(c, a.Status)
		if a.Offline {
			col = k.Orange
		}
		nui.Dot(c, col, 7)
	})
}
