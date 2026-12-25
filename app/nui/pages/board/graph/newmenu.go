package graph

// The Graph's own "＋ New" list: from a right click on the background
// (there), from the ＋ beside a project region's title (in that project),
// from the ＋ at a card's bottom right (under that agent), and N. It is the
// shared panel's (nui/newmenu) with the Graph's hooks: it makes drafts too,
// which no other place does, and typing a program or a role ("Codex",
// "reviewer") offers a draft of it; drafts are made where the list opened,
// selected, undoable. The window's New button is the top bar's.

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/newmenu"
)

// newWhere is where the menu makes things.
type newWhere struct {
	kind    string  // "view", "region", "node" or "bg"
	project string  // a region's project id
	parent  string  // a card's agent (or draft): what is made goes under it
	sx, sy  float32 // the point a draft goes to (view units): the click, or the view's centre
}

// canNew says whether the menu has anything to offer here.
func (g *gview) canNew() bool { return !g.p.Phone && g.full() }

// newMenuOpen says whether the "＋ New" menu shows.
func (g *gview) newMenuOpen() bool {
	m := pageStateOf(g.p.App).newMenu
	return m != nil && m.Peek()
}

// openNew opens the menu for at, beside the button (or the point) at r in
// the window.
func (g *gview) openNew(at newWhere, r ui.Rect) {
	if !g.canNew() || g.newMenuOpen() {
		return
	}
	st := pageStateOf(g.p.App)
	g.s.lastInput = g.now()
	g.unhover()
	proj := g.projectAt(at)
	h := newmenu.Hooks{Placeholder: nui.T("Search, or type a program or a role"), NoProjects: at.kind == "node", Project: g.projectPath(proj),
		Typed: func(q string) []newmenu.Row { return g.typedRows(at, q) },
		Put: func(ds []client.Draft, own bool) {
			at := at
			if own {
				at.parent, at.project = "", ""
			}
			g.putDrafts(at, ds, "", own)
		}}
	if a := g.findAgent(at.parent); a != nil {
		h.Program = a.Program
	}
	g.p.App.OpenDialog(func(open *ui.Signal[bool]) {
		st.newMenu = open
		ui.OnCleanup(func() { st.newMenu = nil })
		newmenu.Show(g.p, nui.NewAt{Project: proj, Anchor: r}, h, func() { open.Set(false) })
	})
}

// openNewHere is N: the list at the view's top left, making things at the
// view's centre.
func (g *gview) openNewHere() {
	s, b := g.s, g.root.Bounds()
	g.openNew(newWhere{kind: "view", sx: s.W / 2, sy: (s.H + s.top(false)) / 2}, ui.Rect{X: b.X + 16, Y: b.Y + s.top(false), W: 1, H: 1})
}

// roleWords are the words typed for a role, in both languages.
var roleWords = []struct{ role, label, words string }{
	{client.DraftLead, "Add a lead", "lead 主控 负责人"},
	{client.DraftWorker, "Add a member", "member worker 成员 队友"},
	{client.DraftReviewer, "Add a reviewer", "reviewer review 审查 审查人"},
	{client.DraftAdvisor, "Add an advisor", "advisor 顾问"},
}

func roleIcon(role string) string {
	switch role {
	case client.DraftReviewer:
		return "magnifyingglass"
	case client.DraftAdvisor:
		return "suggest"
	case client.DraftLead:
		return "circle.hexagongrid"
	}
	return "person.crop.circle"
}

// projectAt is the project the menu makes things in: the region's, the
// card's, or the one of the region at its point.
func (g *gview) projectAt(at newWhere) string {
	switch {
	case at.project != "":
		return at.project
	case at.parent != "":
		if a := g.findAgent(at.parent); a != nil {
			if t := findTask(g.w(), a.TaskID); t != nil {
				return t.ProjectID
			}
			if d := client.DraftOf(g.w(), *a); d != nil {
				return "p:" + nonEmptyStr(d.Repo, d.Dir)
			}
		}
	}
	wx, wy := g.worldAt(at.sx, at.sy)
	return g.regionProject(wx, wy)
}

// worldAt is the world point at a point of the canvas.
func (g *gview) worldAt(x, y float32) (wx, wy float32) {
	v := g.s.view.Peek()
	return (x - v.tx) / v.k, (y - v.ty) / v.k
}

func (gr *Group) holds(x, y float32) bool {
	return x >= gr.X && x <= gr.X+gr.W && y >= gr.Y && y <= gr.Y+gr.H
}

// regionProject is the project of the region at a world point, or "".
func (g *gview) regionProject(x, y float32) string {
	if CurrentPrefs(g.p.App).GroupBy != ByProject {
		return ""
	}
	for _, gr := range g.s.lay.Peek().Groups {
		if gr.Level == "region" && strings.HasPrefix(gr.Key, "p:") && gr.holds(x, y) {
			return strings.TrimPrefix(baseKey(gr.Key), "p:")
		}
	}
	return ""
}

// typedRows are the rows for what is typed: a program, a role.
func (g *gview) typedRows(at newWhere, q string) []newmenu.Row {
	var rows []newmenu.Row
	hint := nui.T("A draft of it, its editor open")
	for _, pr := range newmenu.Installed(g.w()) {
		if strings.Contains(strings.ToLower(pr.Name), q) || strings.Contains(strings.ToLower(pr.ID), q) {
			rows = append(rows, newmenu.Row{Key: "prog:" + pr.ID, Logo: pr.Icon, Label: nui.T("Add a {0} agent", pr.Name), Hint: hint,
				Run: func() { g.addTyped(at, pr.ID, "") }})
		}
	}
	for _, r := range roleWords {
		if strings.Contains(r.words, q) || strings.Contains(strings.ToLower(nui.T(r.label)), q) {
			rows = append(rows, newmenu.Row{Key: "role:" + r.role, Icon: roleIcon(r.role), Label: nui.T(r.label), Hint: hint,
				Run: func() { g.addTyped(at, "", r.role) }})
		}
	}
	return rows
}

// ── Drafts from the menu ──

// spot is where a draft made for at goes: under the card's agent, in the
// region's project, or where the background was clicked (under the lead
// of the open tree there, else a new tree in the project there); placed
// with the world point it is moved to.
func (g *gview) spot(at newWhere) (d client.Draft, prog string, wx, wy float32, placed bool) {
	switch at.kind {
	case "node":
		if a := g.findAgent(at.parent); a != nil {
			return client.Draft{Parent: a.ID}, a.Program, 0, 0, false
		}
	case "region":
		return client.Draft{Dir: g.projectPath(at.project)}, "", 0, 0, false
	}
	wx, wy = g.worldAt(at.sx, at.sy)
	for _, gr := range g.s.lay.Peek().Groups {
		if gr.Level == "tree" && !gr.Collapsed && gr.TaskID != "" && gr.holds(wx, wy) {
			if lead := g.leadOfTask(gr.TaskID); lead != nil {
				d.Parent, prog = lead.ID, lead.Program
			}
		}
	}
	if d.Parent == "" {
		d.Dir = g.projectPath(g.regionProject(wx, wy))
	}
	return d, prog, wx, wy, true
}

// addTyped adds one draft for at: of program (else the one there), in a
// role ("" a member under a parent, a lead under none).
func (g *gview) addTyped(at newWhere, program, role string) {
	d := client.Draft{}
	switch role {
	case client.DraftAdvisor:
		d = advisorDraft()
	case client.DraftReviewer:
		d = client.Draft{Role: client.DraftReviewer, ReadOnly: true, Duty: nui.T("Reviews the changes before the work is reported done.")}
	case client.DraftLead:
		d = client.Draft{Role: client.DraftLead, MayDelegate: true}
	}
	g.putDrafts(at, []client.Draft{d}, program, false)
}

func advisorDraft() client.Draft {
	return client.Draft{Role: client.DraftAdvisor, Mode: "plan", ReadOnly: true, Duty: nui.T("Reads its work and advises; changes nothing.")}
}

// advisorProgram is the program an advisor runs: Claude where it is
// installed, else program.
func (g *gview) advisorProgram(program string) string {
	for _, pr := range g.w().Programs {
		if pr.ID == "claude" && pr.Installed {
			return "claude"
		}
	}
	return program
}

// putDrafts makes drafts for at: the first where at says, the rest under
// it; program (else the one there) for those without one. The first is
// selected, its editor open; Undo removes them all.
func (g *gview) putDrafts(at newWhere, ds []client.Draft, program string, own bool) {
	s := g.s
	if len(ds) == 0 || !g.canDraft() {
		return
	}
	base, prog, wx, wy, placed := client.Draft{}, "", float32(0), float32(0), false
	if !own {
		base, prog, wx, wy, placed = g.spot(at)
	}
	m := newmenu.DefaultMember(g.w(), nonEmptyStr(program, prog))
	first := ds[0]
	if first.Parent == "" {
		first.Parent = base.Parent
	}
	if first.Dir == "" && first.Parent == "" {
		first.Dir = base.Dir
	}
	if first.Parent == "" || first.Role == client.DraftLead {
		first.Role = "" // a reviewer or an advisor works for an agent: with none here, a draft of its own
	}
	ds = append([]client.Draft{first}, ds[1:]...)
	for i := range ds {
		if d := &ds[i]; d.Program == "" {
			d.Program, d.Model, d.Mode, d.Effort, d.Device = m.Program, m.Model, nonEmptyStr(d.Mode, m.Mode), m.Effort, m.Device
			if d.Role == client.DraftAdvisor {
				d.Program, d.Model = g.advisorProgram(m.Program), ""
			}
		}
	}
	var made []client.Draft
	g.team(func(ctx context.Context, ops client.TeamAPI) error {
		for i, d := range ds {
			if i > 0 {
				d.Parent = made[0].ID
			}
			x, err := ops.PutDraft(ctx, d)
			if err != nil {
				return err
			}
			made = append(made, x)
		}
		return nil
	}, func() {
		if placed && made[0].Parent == "" {
			s.placeAt = &placeT{id: made[0].ID, x: wx, y: wy}
			g.placeNew()
		}
		s.lastInput = g.now()
		g.selectNew(made[0].ID)
		var ids []string
		for _, d := range made {
			ids = append(ids, d.ID)
		}
		g.pushUndo(nui.T("Add"), func(g *gview) { g.deleteDrafts(ids) })
	})
}

// selectNew selects a draft just made, which the workspace may not have yet.
func (g *gview) selectNew(id string) {
	if g.findAgent(id) == nil {
		g.s.newDraft = id
	}
	g.s.selected.Set(id)
}

// deleteDrafts removes drafts, those under the others first.
func (g *gview) deleteDrafts(ids []string) {
	g.leave(ids)
	g.team(func(ctx context.Context, ops client.TeamAPI) error {
		for i := len(ids) - 1; i >= 0; i-- {
			if err := ops.DeleteDraft(ctx, ids[i]); err != nil {
				g.p.App.Update(func() { g.stay(ids) })
				return err
			}
		}
		return nil
	}, func() { g.letGo(ids) })
}
