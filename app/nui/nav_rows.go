package nui

import (
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"slices"
)

// projectRow is a project's row and, open, its teams.
func (a *App) projectRow(c *ui.Context, k *Tokens, v *treeView, p client.Project, head string, filter []string, roots, all []client.Agent) {
	w := v.w
	key := "p:" + p.ID
	open := !a.nav.closed[key] || v.keep != nil
	need := a.needsYou()
	pending, hotN := 0, 0
	for _, ag := range all {
		pending += pendingFor(w, ag.ID)
		if need[ag.ID] {
			hotN++
		}
	}
	on := head == "board" && len(filter) == 1 && filter[0] == p.ID
	ui.Column(c.Key("proj:" + p.ID)).Children(func() {
		row := ui.ButtonBase(c).Height(30).MinWidth(0).Padding(0, 8, 0, 2).Gap(6).Radius(RItem).Justify(ui.Start).Tooltip(p.Path)
		if p.ID != "" {
			row.PopoverMenu(a.ProjectMenu(p), ContextLook(c)) // projectmenu.go
		}
		if on {
			row.Background(k.AccentSoft).TextColor(k.AccentInk)
		} else if row.Hovered() {
			row.Background(k.Hover)
		}
		row.Children(func() {
			label := T("Expand")
			if open {
				label = T("Collapse")
			}
			if twisty(c, k, true, open, label) {
				a.nav.closed[key] = open
			}
			Icon(c, "folder", 15)
			t := ui.Text(c, p.Name).FontSize(FSXs).SingleLine().Grow(1).MinWidth(0).FontWeight(500)
			if on {
				t.FontWeight(600)
			}
			switch {
			case pending > 0:
				Badge(c, pending, 16).Tooltip(T("Awaiting approval · {0}", pending))
			case !open && hotN > 0:
				Badge(c, hotN, 16).Tooltip(T("{0} waiting or in error", hotN))
			case row.Hovered() && p.ID != "" && !p.NoNewWork():
				add := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().TextColor(k.Text3).Label(T("Start agents in this project")).Tooltip(T("Start agents in this project"))
				add.Children(func() { ui.Text(c, "＋").FontSize(13) })
				if add.Clicked() {
					a.OpenNew(NewAt{Project: p.ID, Anchor: add.Bounds()})
				}
			}
			// No count of members: a number on every row said nothing the
			// person acts on; only what waits for them is counted.
			if p.ID != "" {
				if mb := a.ProjectMenuButton(c, p, 18); !row.Hovered() && !mb.Hovered() && !mb.Focused() {
					mb.Opacity(0).Width(0).Margin(0, 0, 0, -6)
				}
			}
		})
		if mark := ProjectMark(p); mark != "" {
			ui.Text(c, mark).FontSize(FSXs).TextColor(k.Orange).SingleLine().Padding(0, 8, 2, 39).
				Tooltip(p.Path)
		}
		if row.Clicked() {
			if p.ID == "" {
				a.Go("/board")
			} else {
				a.Go("/board?project=" + p.ID)
			}
		}
		if !open {
			return
		}
		if len(roots) == 0 {
			ui.Text(c, T("No agents yet")).FontSize(FSXs).TextColor(k.Text3).Padding(2, 0, 4, 40)
			return
		}
		if v.keep != nil {
			roots = slices.DeleteFunc(roots, func(ag client.Agent) bool { return !v.keep[ag.ID] })
		}
		for i, ag := range roots {
			a.agentRow(c, k, v, ag, 1, treeBranch{x: 10, last: i == len(roots)-1})
		}
	})
}

func (a *App) agentRow(c *ui.Context, k *Tokens, v *treeView, ag client.Agent, depth int, branch treeBranch) {
	w, cur, kids, path := v.w, v.cur, v.t.kids, v.path
	const rowHeight = 28
	indent := float32(6 + depth*14)
	group := treeChild(c.Key("agent:"+ag.ID), k, branch, indent, rowHeight)
	if ag.Planned {
		group.Children(func() {
			// A placeholder: no conversation to open yet.
			ui.Row(c).Height(rowHeight).Padding(0, 8, 0, indent+16+6).Gap(6).MinWidth(0).Opacity(.55).
				Tooltip(T(client.NotStartedYet)).Label(RoleName(ag) + " · " + T(client.NotStartedYet)).Children(func() {
				Mark(c, ag.Icon, ag.ProgramName, 16).Radius(4)
				ui.Text(c, RoleName(ag)+" · "+ag.ProgramName).FontSize(FSSm).SingleLine().Grow(1).MinWidth(0)
				ui.Text(c, T("Planned")).FontSize(FSXs).TextColor(k.Text3).Shrink(0)
			})
		})
		return
	}
	ch := kids[ag.ID]
	key := "a:" + ag.ID
	// Open or folded stays as it was: a row opens by itself only on the
	// way to the conversation shown (it and the rows above it) or when
	// something under it waits for the person, and then it stays open
	// until the person folds it. It used to fold again as the
	// person moved on or the wait ended, so the same row was open one time
	// and folded the next.
	open := a.nav.opened[key]
	if v.keep != nil {
		// Filtered: open where a row it keeps is under it.
		open = slices.ContainsFunc(ch, func(x client.Agent) bool { return v.keep[x.ID] })
	} else if !open && !a.nav.closed[key] && len(ch) > 0 {
		auto := path[ag.ID]
		for _, x := range descendants(ag.ID, kids) {
			if x.Shown() == client.StatusWaiting || path[x.ID] {
				auto = true
			}
		}
		if auto {
			open = true
			a.nav.opened[key] = true
		}
	}
	n := pendingFor(w, ag.ID)
	name := RoleName(ag)
	if depth == 1 {
		name = teamName(w, ag)
	}
	if ag.Origin != "" {
		name = "⑂ " + name
	}
	group.Children(func() {
		row := ui.ButtonBase(c).Height(rowHeight).Padding(0, 8, 0, indent).Gap(6).Radius(RItem).Justify(ui.Start).MinWidth(0).Label(name)
		node := NodeOfAgent(w, ag)
		row.PopoverMenu(a.NodeMenu(node), ContextLook(c))
		a.HoverCard(c, row, node)
		on := cur == ag.ID
		if on {
			treeRowFill(row, indent, k.AccentSoft).TextColor(k.AccentInk)
		} else if row.Hovered() {
			treeRowFill(row, indent, k.Hover)
		}
		row.Children(func() {
			label := T("Expand")
			if open {
				label = T("Collapse")
			}
			if twisty(c, k, len(ch) > 0, open, label) {
				a.nav.opened[key] = !open
				a.nav.closed[key] = open
			}
			Mark(c, ag.Icon, ag.ProgramName, 16).Radius(4)
			t := ui.Text(c, name).FontSize(FSSm).SingleLine().Grow(1).MinWidth(0)
			if on {
				t.FontWeight(600)
			}
			if depth == 1 && ag.Origin == "" {
				for _, t := range w.Tasks {
					if t.ID == ag.TaskID {
						a.TreeBadges(c, w, t)
					}
				}
			}
			// No mark for the permission mode here: beside the state's dot
			// a gold diamond on most rows read as noise (the mode shows on
			// the conversation's composer).
			// Folded, a row speaks for those under it too: the approvals,
			// and the most urgent state among them.
			folded := !open && len(ch) > 0
			all, worst := n, a.MarkOf(ag)
			if folded {
				for _, x := range descendants(ag.ID, kids) {
					all += pendingFor(w, x.ID)
					worst = max(worst, a.MarkOf(x))
				}
			}
			// "＋" (add an agent under it) and the "…" show on hover (the
			// "＋" not beside approvals); the "…" stays built (its menu
			// anchors on it).
			if row.Hovered() && all == 0 && a.canAddUnder(node) {
				add := ui.ButtonBase(c).Size(18, 18).Radius(RBtn - 2).Center().Shrink(0).TextColor(k.Text3).
					Label(T("Add an agent under it…")).Tooltip(T("Add an agent under it…"))
				if add.Hovered() {
					add.Background(k.Hover).TextColor(k.Text)
				}
				add.Children(func() { ui.Text(c, "＋").FontSize(13) })
				if add.Clicked() {
					AddAgentUnder(a, ag.ID)
				}
			}
			if mb := a.NodeMenuButton(c, node, 18); !row.Hovered() && !mb.Hovered() && !mb.Focused() {
				mb.Opacity(0).Width(0).Margin(0, 0, 0, -6)
			}
			switch {
			case all > 0:
				Badge(c, all, 16).Tooltip(T("Awaiting approval · {0}", all))
			case ag.Offline && !folded:
				Dot(c, k.Orange, 7) // its machine is away
			default:
				StateMark(c, worst, 7)
			}
		})
		// The conversation shown is in view whenever the route changes.
		if on && a.nav.revealed != a.Router.Path() {
			a.nav.revealed = a.Router.Path()
			row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
		}
		if row.Clicked() {
			a.OpenAgent(row, ag)
		}
		a.SplitLinks(c, w, ag.ID, float32(6+(depth+1)*14))
		if open {
			// Finished and asleep members fold into one quiet row.
			var shown, done []client.Agent
			for _, x := range ch {
				if finished(w, x, kids) && !path[x.ID] {
					done = append(done, x)
				} else {
					shown = append(shown, x)
				}
			}
			if len(done) < 2 {
				shown, done = ch, nil
			}
			if v.keep != nil {
				shown, done = slices.DeleteFunc(slices.Clone(ch), func(ag client.Agent) bool { return !v.keep[ag.ID] }), nil
			}
			childBranch := treeBranch{x: indent + 8}
			rows := foldSubs(shown)
			for i, r := range rows {
				childBranch.last = i == len(rows)-1 && len(done) == 0
				if len(r) > 1 {
					a.subFoldRow(c, k, v, ag.ID, r, depth+2, childBranch)
				} else {
					a.agentRow(c, k, v, r[0], depth+1, childBranch)
				}
			}
			if len(done) > 0 {
				a.finishedRow(c, k, v, ag.ID, done, depth+1, childBranch)
			}
		}
	})
}

// foldSubs groups a member's children into rows: the sub-agents its
// program spawned that share a name (two or more) make one row, at the
// place of the first of them; every other child is a row of its own.
func foldSubs(ch []client.Agent) [][]client.Agent {
	n := map[string]int{}
	for _, x := range ch {
		if InProgram(x) {
			n[RoleName(x)]++
		}
	}
	var rows [][]client.Agent
	at := map[string]int{}
	for _, x := range ch {
		name := RoleName(x)
		if !InProgram(x) || n[name] < 2 {
			rows = append(rows, []client.Agent{x})
			continue
		}
		if i, ok := at[name]; ok {
			rows[i] = append(rows[i], x)
			continue
		}
		at[name] = len(rows)
		rows = append(rows, []client.Agent{x})
	}
	return rows
}

// subFoldRow is one quiet row for the same-named sub-agents a member's
// program spawned ("Explore ×5"), a level further in: their program, the
// most urgent state among them and their approvals. It opens the
// parent's conversation at the most urgent (then latest) one's card. No
// "＋" and no menu: they are the program's, not the team's.
func (a *App) subFoldRow(c *ui.Context, k *Tokens, v *treeView, parent string, subs []client.Agent, depth int, branch treeBranch) {
	w := v.w
	const rowHeight = 28
	indent := float32(6 + depth*14)
	first := subs[0]
	pick, pending, on := first, 0, false
	for _, x := range subs {
		pending += pendingFor(w, x.ID)
		if ux, up := urgency(x.Shown()), urgency(pick.Shown()); ux > up || (ux == up && x.Updated.After(pick.Updated)) {
			pick = x
		}
		on = on || v.cur == x.ID
	}
	name := T("{0} ×{1}", RoleName(first), len(subs))
	treeChild(c.Key("subs:"+parent+":"+RoleName(first)), k, branch, indent, rowHeight).Children(func() {
		row := ui.ButtonBase(c).Height(rowHeight).Padding(0, 8, 0, indent).Gap(6).Radius(RItem).Justify(ui.Start).MinWidth(0).Label(name)
		if on {
			treeRowFill(row, indent, k.AccentSoft).TextColor(k.AccentInk)
		} else if row.Hovered() {
			treeRowFill(row, indent, k.Hover)
		}
		row.Children(func() {
			// A twisty's empty place, as on every other leaf: the mark
			// sits a level in from its siblings' (SPEC §1), not 8 left
			// of where a row at its depth puts it, and the guide's stub
			// ends as far from it as theirs do from theirs.
			twisty(c, k, false, false, "")
			Mark(c, first.Icon, first.ProgramName, 16).Radius(4)
			ui.Text(c, name).FontSize(FSSm).SingleLine().Grow(1).MinWidth(0)
			if pending > 0 {
				Badge(c, pending, 16).Tooltip(T("Awaiting approval · {0}", pending))
			} else {
				StatusDot(c, pick.Shown(), 7)
			}
		})
		if row.Clicked() {
			a.OpenAgent(row, pick)
		}
	})
}

// Inset the paint while preserving the full row's input and anchor bounds.
func treeRowFill(row ui.Element, indent float32, color ui.Color) ui.Element {
	return row.Draw(func(p *ui.Painter, r ui.Rect) {
		r.X += indent
		r.W -= indent
		if r.W > 0 {
			p.Fill(r, color, RItem)
		}
	})
}

type treeBranch struct {
	x    float32
	last bool
}

// A nonfinal sibling carries the guide alongside its entire subtree.
func treeChild(c *ui.Context, k *Tokens, branch treeBranch, indent, rowHeight float32) ui.Element {
	color := k.SheetBG.Mix(k.Text3, .25)
	return ui.Column(c).MinWidth(0).Draw(func(p *ui.Painter, r ui.Rect) {
		x := r.X + branch.x
		mid := rowHeight / 2
		height := r.H
		if branch.last {
			height = mid
		}
		p.Fill(ui.Rect{X: x, Y: r.Y, W: 1, H: height}, color, 0)
		p.Fill(ui.Rect{X: x, Y: r.Y + mid - 1, W: indent - branch.x - 1, H: 1}, color, 0)
	})
}

// finished: a member whose work is over (it reported done or failed, or
// sleeps) with nothing under it wanting the person or at work.
func finished(w *client.Workspace, x client.Agent, kids map[string][]client.Agent) bool {
	if x.Planned || x.Role == client.RoleLead || x.Role == client.RoleSubagent || pendingFor(w, x.ID) > 0 {
		return false
	}
	switch {
	case x.Asleep, x.Status == client.StatusDone:
	case (x.ReportStatus == "done" || x.ReportStatus == "failed") && (x.Status == client.StatusIdle || x.Status == client.StatusStopped):
	default:
		return false
	}
	for _, y := range descendants(x.ID, kids) {
		if urgency(y.Shown()) >= urgency(client.StatusRunning) || pendingFor(w, y.ID) > 0 {
			return false
		}
	}
	return true
}

// finishedRow is the quiet "N finished" row of a team's finished members;
// it opens them (and remembers it).
func (a *App) finishedRow(c *ui.Context, k *Tokens, v *treeView, parent string, done []client.Agent, depth int, branch treeBranch) {
	key := "f:" + parent
	open := a.nav.opened[key]
	label := T("{0} finished", len(done))
	indent := float32(6 + depth*14)
	const rowHeight = 26
	branch.last = !open
	treeChild(c.Key("fin:"+parent), k, branch, indent, rowHeight).Children(func() {
		row := ui.ButtonBase(c).Height(rowHeight).Padding(0, 8, 0, indent).Gap(6).Radius(RItem).
			Justify(ui.Start).MinWidth(0).Label(label).TextColor(k.Text3)
		if row.Hovered() {
			treeRowFill(row, indent, k.Hover).TextColor(k.Text2)
		}
		tw := false
		row.Children(func() {
			tw = twisty(c, k, true, open, label)
			ui.Text(c, label).FontSize(FSXs).SingleLine().Grow(1).MinWidth(0)
		})
		if tw || row.Clicked() {
			a.nav.opened[key] = !open
		}
	})
	if open {
		for i, x := range done {
			branch.last = i == len(done)-1
			a.agentRow(c, k, v, x, depth, branch)
		}
	}
}

// descendants are the agents under id in the tree (planned ones aside).
func descendants(id string, kids map[string][]client.Agent) []client.Agent {
	var out []client.Agent
	for _, x := range kids[id] {
		if x.Planned {
			continue
		}
		out = append(out, x)
		out = append(out, descendants(x.ID, kids)...)
	}
	return out
}

// urgency orders states by how much they want the person: waiting for
// them, then an error, then running, then done; the rest alike.
func urgency(s client.Status) int {
	switch s {
	case client.StatusWaiting:
		return 4
	case client.StatusError:
		return 3
	case client.StatusRunning, client.StatusStarting:
		return 2
	case client.StatusDone, client.StatusIdle:
		return 1
	}
	return 0
}
