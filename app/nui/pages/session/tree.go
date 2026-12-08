package session

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// up is an agent's parent in the tree: the agent that started it, or the
// session it was forked from.
func up(a client.Agent) string {
	if a.ParentID != "" {
		return a.ParentID
	}
	return a.Origin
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
	root, ok := findAgent(all, d.Agent.ID)
	if !ok {
		root = d.Agent
	}
	for i := 0; i < 20 && up(root) != ""; i++ {
		p, ok := findAgent(all, up(root))
		if !ok {
			break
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
			if up(k) == a.ID && k.ID != a.ID {
				walk(k, depth+1)
			}
		}
	}
	walk(root, 0)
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
	nui.SectLabel(c, nui.T("This agent tree")).Padding(0, 6, 4, 6)
	nui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Gap(6).Children(func() {
			for _, r := range treeRows(d, w) {
				treeAgentRow(c.Key(r.a.ID), p, d, all, r)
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
}

func treeAgentRow(c *ui.Context, p *nui.Page, d *client.SessionDetail, all []client.Agent, r treeRow) {
	k := nui.Tok(c)
	a := r.a
	sub := a.Role == client.RoleSubagent
	label := nui.RoleName(a) + " · " + a.ProgramName
	if sub {
		label = a.Name
	}
	if a.Origin != "" {
		label = "⑂ " + label
	}
	note := ""
	switch {
	case a.ID == d.Agent.ID:
		note = nui.T("Current session")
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
	on := a.ID == d.Agent.ID
	b := ui.ButtonBase(c).MinHeight(44).Padding(6, 8).Gap(8).Radius(10).MarginLeft(float32(r.depth) * 16).Justify(ui.Start).Label(label)
	if on {
		b.Background(k.AccentSoft)
	} else if b.Hovered() {
		b.Background(k.Hover)
	}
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
