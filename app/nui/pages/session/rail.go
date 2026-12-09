package session

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The agent tree column folds to a rail of the agents' marks and status
// dots, by its button or ⌥⌘T, and unfolds the same way: the person's
// choice, kept between launches. Nothing folds it by itself.

// treeRail is whether the tree column is folded to its rail.
var treeRail bool

// railLoaded is whether treeRail was read from the preferences.
var railLoaded bool

const (
	railW   = 56
	railKey = "session.treeRail"
)

// loadRail reads the choice, once.
func loadRail(a *nui.App) {
	if !railLoaded {
		railLoaded = true
		a.LoadPref(railKey, &treeRail)
	}
}

// toggleRail folds or unfolds the tree column and keeps the choice.
func toggleRail(a *nui.App) {
	treeRail = !treeRail
	a.SavePref(railKey, treeRail)
}

// foldButton folds the tree column, or unfolds the rail.
func foldButton(c *ui.Context, p *nui.Page) {
	label := nui.T("Fold the agent tree · ⌥⌘T")
	if treeRail {
		label = nui.T("Unfold the agent tree · ⌥⌘T")
	}
	if nui.IconBtn(c, "sidebar.left", label, 14).Shrink(0).Clicked() {
		toggleRail(p.App)
	}
}

// treePanel is the tree column beside the conversation (tw wide), or its
// rail; ⌥⌘T folds and unfolds it while it shows.
func treePanel(c *ui.Context, p *nui.Page, d *client.SessionDetail, w *client.Workspace, tw float32) {
	if c.Shortcut(ui.Cmd|ui.Alt, ui.KeyT) {
		toggleRail(p.App)
	}
	if !treeRail {
		nui.Panel(c).Width(tw).Shrink(0).Padding(16, 12).Label(nui.T("Agent tree")).Children(func() {
			tree(c, p, d, w)
		})
		return
	}
	nui.Panel(c).Width(railW).Shrink(0).Padding(12, 0).Gap(8).AlignItems(ui.Center).Label(nui.T("Agent tree")).Children(func() {
		foldButton(c, p)
		nui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).Gap(6).FillWidth().AlignItems(ui.Center).Children(func() {
				for _, a := range railAgents(d, w) {
					railRow(c.Key(a.ID), p, d, a)
				}
			})
		})
	})
}

// railAgents are the agents the tree column shows, in its order.
func railAgents(d *client.SessionDetail, w *client.Workspace) []client.Agent {
	var out []client.Agent
	if treeView == "project" && d.Task.ProjectID != "" && w != nil {
		for _, g := range projectGroups(d, w, d.Task.ProjectID) {
			for _, r := range g.rows {
				out = append(out, r.a)
			}
		}
		return out
	}
	for _, r := range treeRows(d, w) {
		out = append(out, r.a)
	}
	return out
}

// railRow is an agent on the rail: its mark and status dot, its name in
// the tooltip; a click opens it as the tree's row does, a right-click its
// menu.
func railRow(c *ui.Context, p *nui.Page, d *client.SessionDetail, a client.Agent) {
	k := nui.Tok(c)
	name := treeLabel(a)
	b := ui.ButtonBase(c).Size(40, 40).Radius(10).Center().Label(name).Tooltip(name)
	if a.Planned {
		b.Opacity(.55).Disabled(true).Tooltip(name + " · " + nui.T(client.NotStartedYet))
	} else {
		if a.ID == d.Agent.ID {
			b.Background(k.AccentSoft)
		} else if b.Hovered() {
			b.Background(k.Hover)
		}
		b.PopoverMenu(p.App.NodeMenu(nui.NodeOfAgent(p.App.Workspace(), a)), nui.ContextLook(c))
		if b.Clicked() {
			treeOpen(p, b, d, a)
		}
	}
	b.Children(func() {
		ui.Box(c).Size(24, 24).Children(func() {
			nui.Mark(c, a.Icon, a.ProgramName, 24)
			if a.Planned {
				return
			}
			col := nui.StatusColor(c, a.Status)
			if a.Offline {
				col = k.Orange
			}
			ui.Box(c).Absolute().Right(-3).Bottom(-3).Size(10, 10).Radius(5).Background(k.SheetBG).Center().Children(func() {
				nui.Dot(c, col, 7)
			})
		})
	})
}

// treeLabel names an agent in the tree: its role and program, a
// sub-agent's own name, the advisor's model; a fork marked ⑂.
func treeLabel(a client.Agent) string {
	label := nui.RoleName(a) + " · " + a.ProgramName
	if a.Role == client.RoleSubagent {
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
	return label
}

// treeOpen opens what a click on the tree's row of a opens: its
// conversation (a sub-agent's parent's) in the focused column's place, or
// beside it with ⌘.
func treeOpen(p *nui.Page, b ui.Element, d *client.SessionDetail, a client.Agent) {
	to := a.ID
	if a.Role == client.RoleSubagent && a.ParentID != "" {
		to = a.ParentID
	}
	if nui.Beside(p.App, b, to) {
		return
	}
	if to != d.Agent.ID {
		p.Replace("/session/" + to)
	}
}
