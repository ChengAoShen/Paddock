package nui

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The navigation panel of frame.tsx: the places, the project tree (each
// project's agent forest), the machines, and Settings at the bottom with
// the gateway's dot. On the icon rail the tree and the machines are an
// icon each that opens them beside it.

func (a *App) navPanel(c *ui.Context, rail bool) {
	k := Tok(c)
	w := a.Workspace()
	head, _ := splitPath(a.Router.Path())
	width, pad := float32(NavW), float32(10)
	if rail {
		width, pad = RailW, 6
	}
	p := Glass(c, ui.Column(c).Absolute().Left(InsetPx).Top(BarH+InsetPx).Bottom(InsetPx).Width(width).
		Radius(RPanel).Padding(14, pad).Gap(2).ZIndex(1)).Label(T("Main navigation"))
	p.Children(func() {
		// The places stay put; only the projects and machines under the
		// line scroll (the whole column scrolled, the places with it).
		ui.Column(c).Gap(2).Shrink(0).Children(func() {
			{
				approvals, sessions := 0, 0
				if w != nil {
					approvals = len(w.Approvals)
					for _, ag := range w.Agents {
						if ag.Role != client.RoleSubagent && !IsHistory(ag) {
							sessions++
						}
					}
				}
				a.navItem(c, k, rail, head, "/board", "board", T("Team board"), func() {
					if approvals > 0 {
						Badge(c, approvals, 18).Tooltip(T("Awaiting approval · {0}", approvals))
					}
				}, approvals)
				inbox := a.InboxCount()
				a.navItem(c, k, rail, head, "/sessions", "bubble", T("Conversations"), func() {
					if inbox > 0 {
						Badge(c, inbox, 18).Tooltip(T("Needs your attention · {0}", inbox))
						return
					}
					Count(c, sessions)
				}, inbox)
				a.navItem(c, k, rail, head, "/rules", "bolt", T("Rules"), nil, 0)
				a.navItem(c, k, rail, head, "/quotas", "chart", T("Subscriptions"), nil, 0)
				a.navItem(c, k, rail, head, "/routing", "routes", T("Routing & groups"), nil, 0)
				a.navItem(c, k, rail, head, "/deliverables", "photo.on.rectangle", T("Deliverables"), nil, 0)
				a.navItem(c, k, rail, head, "/agents", "cpu", T("Agent programs"), nil, 0)
				a.navItem(c, k, rail, head, "/library", "books.vertical", T("Extensions"), nil, 0)
				a.navItem(c, k, rail, head, "/browser", "globe", T("Browser"), nil, 0)
			}
		})
		if w != nil {
			ui.Box(c).Height(1).Shrink(0).Background(k.Hairline).Margin(8, 6, 4, 6)
		}
		ui.Column(c).Grow(1).MinHeight(0).Gap(2).Children(func() {
			if w == nil {
				return
			}
			if rail {
				hot := len(a.needsYou())
				a.railFlyout(c, k, "projects", "folder", T("Projects"), hot, func() { a.projectTree(c, k, w, head) })
				a.railFlyout(c, k, "machines", "device", T("Machines"), machineWarnings(w), func() { a.machineRows(c, k, w, false) })
				return
			}
			a.projectHead(c, k)
			projectsOpen := !a.nav.closed["s:projects"]
			if projectsOpen {
				navSectionScroll(c.Key("project-scroll")).Children(func() {
					a.projectTree(c, k, w, head)
				})
			}
			a.sectionHead(c, k, "s:machines", T("Machines"), machineWarnings(w), nil)
			if !a.nav.closed["s:machines"] {
				list := navSectionScroll(c.Key("machine-scroll"))
				if projectsOpen {
					list.MaxHeight(142)
				}
				list.Children(func() {
					ui.Column(c).Gap(2).Children(func() {
						a.machineRows(c, k, w, false)
						add := ui.ButtonBase(c).Height(30).Margin(4, 10).Radius(RItem).Border(1, k.Dash).BorderStyle(ui.BorderDashed).
							Tooltip(T("Add a machine over SSH"))
						add.Children(func() {
							ui.Text(c, "＋ "+T("Add a machine over SSH")).FontSize(FSSm).TextColor(k.Text2).SingleLine()
						})
						if add.Clicked() {
							a.Go("/devices?add=ssh")
						}
					})
				})
			}
		})
		a.appUpdateRow(c, k, rail)
		if rail {
			// The rail: the gear centered as the other icons, the
			// gateway's state a dot on its corner.
			ui.Column(c).Children(func() {
				a.navItem(c, k, rail, head, "/settings", "gearshape", T("Settings"), nil, 0)
				if w != nil {
					a.gatewayDot(c, k, w, true)
				}
			})
		} else {
			// Selected, the highlight spans the row, the gateway's dot
			// included, as a project's row does.
			row := ui.Row(c).Gap(4).Radius(RItem)
			on := head == "settings" && w != nil
			if on {
				row.Background(k.AccentSoft)
			}
			row.Children(func() {
				item := a.navItem(c, k, rail, head, "/settings", "gearshape", T("Settings"), nil, 0).Grow(1)
				if on {
					item.Background(ui.Color{})
				}
				if w != nil {
					a.gatewayDot(c, k, w, false)
				}
			})
		}
	})
	a.persistNav()
}

// Place the scrollbar in the panel's right padding so scrolling and
// non-scrolling rows have the same width.
func navSectionScroll(c *ui.Context) ui.Element {
	return Scroll(c).MinHeight(36).Shrink(1).Margin(0, -ScrollGutter, 0, -4).PaddingLeft(4)
}

// navItem is a place in the sidebar (.nav): its icon, filled when on, its
// label, and what follows (a badge, a count). On the rail only the icon
// shows, with the badge over its corner.
func (a *App) navItem(c *ui.Context, k *Tokens, rail bool, head, path, icon, label string, trail func(), railBadge int) ui.Element {
	on := head == strings.TrimPrefix(path, "/")
	b := ui.ButtonBase(c).Height(34).Padding(0, 10).Gap(10).Radius(RItem).Justify(ui.Start).Label(label)
	if rail {
		b.Padding(0).Justify(ui.Center).Tooltip(label)
	}
	if on {
		b.Background(k.AccentSoft).TextColor(k.AccentInk)
	} else {
		b.TextColor(k.Text)
		if b.Hovered() {
			b.Background(k.Hover)
		}
	}
	b.Children(func() {
		var glyph, text ui.Element
		if on {
			glyph = IconFill(c, icon, 16)
		} else {
			glyph = Icon(c, icon, 16)
		}
		if rail {
			if railBadge > 0 {
				Badge(c, railBadge, 15).Absolute().Top(1).Right(2)
			}
		} else {
			text = ui.Text(c, label).SingleLine().Grow(1)
			if on {
				text.FontWeight(600)
			}
		}
		if inspectButton != nil {
			inspectButton(label, b, glyph, text)
		}
		if rail {
			return
		}
		if trail != nil {
			trail()
		}
	})
	if b.Clicked() {
		a.Go(path)
	}
	return b
}

// sectionHead is a collapsible section of the sidebar (projects,
// machines); collapsed, it shows how many need a look.
func (a *App) sectionHead(c *ui.Context, k *Tokens, key, label string, badge int, extra func()) {
	open := !a.nav.closed[key]
	ui.Row(c).Gap(4).Margin(18, 10, 6, 10).AlignItems(ui.Center).Shrink(0).Children(func() {
		b := ui.ButtonBase(c).Gap(4).TextColor(k.Text3).Label(label).Shrink(0)
		b.Children(func() {
			if open {
				Icon(c, "chevron.down", 10)
			} else {
				Icon(c, "chevron.right", 10)
			}
			ui.Text(c, label).FontSize(FSXs).FontWeight(600).LetterSpacing(0.44)
		})
		if b.Clicked() {
			a.nav.closed[key] = open
		}
		if !open && badge > 0 {
			Badge(c, badge, 16)
		}
		ui.Spacer(c)
		if extra != nil {
			extra()
		}
	})
}

// twisty is the small open/close arrow of a tree row (.tw); nil space
// when the row has no children.
func twisty(c *ui.Context, k *Tokens, has, open bool, label string) bool {
	if !has {
		ui.Box(c).Size(16, 16).Shrink(0)
		return false
	}
	b := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().Shrink(0).TextColor(k.Text3).Label(label)
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	b.Children(func() {
		if open {
			Icon(c, "chevron.down", 10)
		} else {
			Icon(c, "chevron.right", 10)
		}
	})
	return b.Clicked()
}

// ProjectOf is the project an agent works in, through its task.
func ProjectOf(w *client.Workspace, ag client.Agent) string {
	for _, t := range w.Tasks {
		if t.ID == ag.TaskID {
			return t.ProjectID
		}
	}
	return ""
}

func pendingFor(w *client.Workspace, id string) int {
	n := 0
	for _, p := range w.Approvals {
		if p.SessionID == id {
			n++
		}
	}
	return n
}

// agentTree is the sidebar's tree of a workspace's agents. A conversation
// handed off is the history of the one that took it over (that one's
// first line opens it), not a row; what hung under it hangs where it did.
// The teammates a team was set up with and its lead has not started yet
// stand under the lead (planned, dimmed).
type agentTree struct {
	byID   map[string]client.Agent
	agents []client.Agent // the rows, history aside
	kids   map[string][]client.Agent
}

// treeMemo is the agent tree of the last workspace a view built it for:
// the tree, the crumbs and their lists read it at each build, and it is
// the same until another workspace is read.
type treeMemo struct {
	w      *client.Workspace
	agents *client.Agent // w.Agents as it was (an edit in place changes it)
	n, nt  int
	t      *agentTree
}

// agentTree is newAgentTree(w), built once for each workspace read.
func (a *App) agentTree(w *client.Workspace) *agentTree {
	var first *client.Agent
	if len(w.Agents) > 0 {
		first = &w.Agents[0]
	}
	m := &a.nav.tree
	if m.t == nil || m.w != w || m.agents != first || m.n != len(w.Agents) || m.nt != len(w.Tasks) {
		*m = treeMemo{w: w, agents: first, n: len(w.Agents), nt: len(w.Tasks), t: newAgentTree(w)}
	}
	return m.t
}

func newAgentTree(w *client.Workspace) *agentTree {
	t := &agentTree{byID: map[string]client.Agent{}, kids: map[string][]client.Agent{}}
	for _, ag := range w.Agents {
		t.byID[ag.ID] = ag
		if !IsHistory(ag) {
			t.agents = append(t.agents, ag)
		}
	}
	for _, ag := range append(slices.Clone(t.agents), client.PlannedAgents(w)...) {
		if p := t.up(ag); p != "" && p != ag.ID {
			t.kids[p] = append(t.kids[p], ag)
		}
	}
	return t
}

// up is the row ag stands under ("" for a team's root).
func (t *agentTree) up(ag client.Agent) string {
	p := parentOf(ag)
	for i := 0; i < 20; i++ {
		x, ok := t.byID[p]
		if !ok || !IsHistory(x) {
			break
		}
		p = parentOf(x)
	}
	return p
}

// rowOrder is where a row of the tree sorts: its class (something needs
// the person, at work, the rest) and the time it was placed at.
type rowOrder struct {
	class int
	at    time.Time
}

// placed is a row's place. A row is placed anew only when its class
// changes, and not while the pointer is over the tree: work going on,
// which moves its time, does not move it, and no row jumps from under
// the pointer.
func (a *App) placed(key string, class int, at time.Time) rowOrder {
	o, ok := a.nav.order[key]
	if !ok || (o.class != class && !a.nav.overTree) {
		o = rowOrder{class, at}
		a.nav.order[key] = o
	}
	return o
}

// treeView is what the rows of the tree are drawn with.
type treeView struct {
	w    *client.Workspace
	t    *agentTree
	cur  string          // the conversation shown
	path map[string]bool // it and the rows above it
	keep map[string]bool // with a filter: the rows it keeps (nil: all)
}

func (a *App) projectHead(c *ui.Context, k *Tokens) {
	need := a.needsYou()
	a.sectionHead(c, k, "s:projects", T("Projects"), len(need), func() {
		if !a.nav.closed["s:projects"] {
			a.treeFilterBox(c, k) // in the head's own row, before the ＋
		}
		b := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().TextColor(k.Text3).Label(T("Start agents in a project")).Tooltip(T("Start agents in a project"))
		if b.Hovered() {
			b.Background(k.Hover).TextColor(k.Text)
		}
		b.Children(func() { ui.Text(c, "＋").FontSize(13) })
		if b.Clicked() {
			a.Go("/new")
		}
	})
}

// projectTree: project → its agent forest, one tree per agent started in
// it, with workers, sub-agents and forks under the agent they came from.
// A project opens the board filtered to it; an agent opens its session.
func (a *App) projectTree(c *ui.Context, k *Tokens, w *client.Workspace, head string) {
	need := a.needsYou()
	t := a.agentTree(w)
	kids := t.kids
	cur := ""
	if head == "session" {
		_, cur = splitPath(a.Router.Path())
	}
	// The conversation shown is in view, with its team: the rows above it
	// open, and its own.
	path := map[string]bool{}
	if x, ok := t.byID[cur]; ok {
		path[cur] = true
		for i := 0; i < 20; i++ {
			p := t.up(x)
			if p == "" || path[p] {
				break
			}
			path[p] = true
			x = t.byID[p]
		}
	}
	filter := projectFilter(a.Router.Query("project"))
	projects := append([]client.Project(nil), w.Projects...)
	orphans := false
	for _, ag := range t.agents {
		if t.up(ag) == "" && !hasProject(projects, ProjectOf(w, ag)) {
			orphans = true
		}
	}
	// Projects keep the place they were first seen at: the Hub lists them
	// by the session that moved last, which reordered them as agents
	// worked. One that comes later goes on top, as it is the newest.
	first := len(a.nav.order) == 0
	for i, p := range projects {
		if _, ok := a.nav.order["p:"+p.ID]; !ok {
			at := time.Unix(0, 0).Add(-time.Duration(i) * time.Second) // in the order listed
			if !first {
				at = time.Now()
			}
			a.placed("p:"+p.ID, 0, at)
		}
	}
	sort.SliceStable(projects, func(i, j int) bool {
		return a.nav.order["p:"+projects[i].ID].at.After(a.nav.order["p:"+projects[j].ID].at)
	})
	if orphans {
		projects = append(projects, client.Project{ID: "", Name: T("Other")})
	}
	// A team's class: something in it needs the person (2), something in
	// it works (1), or neither.
	class := func(ag client.Agent) int {
		c := 0
		for _, x := range append(descendants(ag.ID, kids), ag) {
			switch {
			case need[x.ID] || x.Status == client.StatusWaiting || pendingFor(w, x.ID) > 0:
				return 2
			case x.Status == client.StatusRunning || x.Status == client.StatusStarting:
				c = 1
			}
		}
		return c
	}
	q := strings.ToLower(strings.TrimSpace(a.nav.filter))
	tree := ui.Column(c).Gap(2)
	a.nav.overTree = tree.Hovered()
	tree.Children(func() {
		shown := 0
		for _, p := range projects {
			var roots, all []client.Agent
			for _, ag := range t.agents {
				if ProjectOf(w, ag) != p.ID && !(p.ID == "" && !hasProject(w.Projects, ProjectOf(w, ag))) {
					continue
				}
				all = append(all, ag)
				if t.up(ag) == "" {
					roots = append(roots, ag)
				}
			}
			// Teams that need the person first, then those at work, then the
			// latest; a team moves only when its class changes.
			// A team's class reads all of it: once a team, not at each
			// comparison.
			classes := make(map[string]int, len(roots))
			for _, r := range roots {
				classes[r.ID] = class(r)
			}
			sort.SliceStable(roots, func(i, j int) bool {
				oi, oj := a.placed(roots[i].ID, classes[roots[i].ID], roots[i].Updated), a.placed(roots[j].ID, classes[roots[j].ID], roots[j].Updated)
				if oi.class != oj.class {
					return oi.class > oj.class
				}
				if !oi.at.Equal(oj.at) {
					return oi.at.After(oj.at)
				}
				return roots[i].ID < roots[j].ID
			})
			v := &treeView{w: w, t: t, cur: cur, path: path}
			if q != "" && !strings.Contains(strings.ToLower(p.Name), q) {
				// The filter keeps the rows it matches and those above them.
				v.keep = map[string]bool{}
				for _, ag := range all {
					if !strings.Contains(strings.ToLower(a.rowWords(w, ag)), q) {
						continue
					}
					for x, i := ag, 0; i < 20; i++ {
						v.keep[x.ID] = true
						u, ok := t.byID[t.up(x)]
						if !ok {
							break
						}
						x = u
					}
				}
				if len(v.keep) == 0 {
					continue
				}
			}
			shown++
			a.projectRow(c, k, v, p, head, filter, roots, all)
		}
		if q != "" && shown == 0 {
			ui.Text(c, T("Nothing matches “{0}”", strings.TrimSpace(a.nav.filter))).FontSize(FSXs).TextColor(k.Text3).Padding(4, 10)
		}
	})
}

// rowWords are what the filter looks in for an agent's row: its name, its
// task's title, its program and its state.
func (a *App) rowWords(w *client.Workspace, ag client.Agent) string {
	words := []string{RoleName(ag), ag.ProgramName, StatusText(ag.Status), string(ag.Status)}
	for _, t := range w.Tasks {
		if t.ID == ag.TaskID && t.Lead == ag.ID {
			words = append(words, t.Title)
		}
	}
	if n := pendingFor(w, ag.ID); n > 0 {
		words = append(words, StatusText(client.StatusWaiting), T("Awaiting approval · {0}", n))
	}
	return strings.Join(words, " ")
}

// openSearch opens the tree's filter box and gives it the focus.
func (n *navState) openSearch() {
	n.searching, n.focus, n.grace = true, true, 3
}

// treeFilterBox is the filter in the Projects head's row, before its ＋:
// a magnifying glass that opens, when clicked (or ⌘⇧F), into a box that
// narrows the tree to the rows whose name, program or state holds what is
// typed. Escape clears it; empty and left, it folds back to the glass.
func (a *App) treeFilterBox(c *ui.Context, k *Tokens) {
	if !a.nav.searching && a.nav.filter == "" {
		b := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().Shrink(0).TextColor(k.Text3).
			Label(T("Filter the projects")).Tooltip(T("Filter the projects") + " (⌘⇧F)")
		if b.Hovered() {
			b.Background(k.Hover).TextColor(k.Text)
		}
		b.Children(func() { Icon(c, "magnifyingglass", 11) })
		if b.Clicked() {
			a.nav.openSearch()
		}
		return
	}
	ui.Row(c).Height(22).Grow(8).MinWidth(0).Margin(0, 2, 0, 6).Padding(0, 2, 0, 6).Gap(4).Radius(RBtn).Background(k.Well).
		Tooltip(T("Filter the projects") + " (⌘⇧F)").Children(func() {
		Icon(c, "magnifyingglass", 11).TextColor(k.Text3)
		in := ui.TextInputBase(c, &a.nav.filter).Grow(1).MinWidth(0).FontSize(FSXs).Label(T("Filter the projects"))
		switch {
		case a.nav.focus:
			a.nav.focus = false
			in.Focus()
		case a.nav.grace > 0:
			a.nav.grace--
		case !in.Focused() && a.nav.filter == "":
			a.nav.searching = false
		}
		if in.Shortcut(0, ui.KeyEscape) {
			a.nav.filter, a.nav.searching = "", false
		}
		if a.nav.filter == "" {
			return
		}
		x := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().Shrink(0).TextColor(k.Text3).Label(T("Clear")).Tooltip(T("Clear") + " (Esc)")
		if x.Hovered() {
			x.Background(k.Hover).TextColor(k.Text)
		}
		x.Children(func() { Icon(c, "xmark", 9) })
		if x.Clicked() {
			a.nav.filter, a.nav.searching = "", false
		}
	})
}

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
					a.Go("/new?project=" + p.ID)
				}
			case !row.Hovered() || p.ID == "":
				Count(c, len(all))
			}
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

// needsYou are the conversations the inbox has waiting on the person or
// failed: the sidebar counts what waits as the Conversations page's inbox
// does (hand-off history and sub-agents aside, marked read aside).
func (a *App) needsYou() map[string]bool {
	m := map[string]bool{}
	for _, it := range a.Inbox() {
		if it.Urgent() || it.Reason == client.InboxError {
			m[it.SessionID] = true
		}
	}
	return m
}

// InProgram is a sub-agent the agent's program runs itself (Claude Code's
// Task, Codex's spawned agents): its steps are in its parent's
// conversation, it has none of its own to open.
func InProgram(ag client.Agent) bool { return ag.Role == client.RoleSubagent && ag.ParentID != "" }

// OpenAgent opens ag's conversation for a click on el (⌘-click: beside the
// one shown). An in-program sub-agent's is its parent's, shown at its
// card (TakeSubSeek).
func (a *App) OpenAgent(el ui.Element, ag client.Agent) {
	to := ag.ID
	if InProgram(ag) {
		to = a.seekSub(ag.ParentID, ag.ID)
	}
	if !Beside(a, el, to) {
		a.Go("/session/" + to)
	}
}

// seekSub asks parent's conversation to show sub's card; it returns parent.
func (a *App) seekSub(parent, sub string) string {
	if a.subSeek == nil {
		a.subSeek = map[string]string{}
	}
	a.subSeek[parent] = sub
	return parent
}

// AddAgentUnder opens the sheet that adds an agent under agent id (the
// addagent page sets it): the sidebar's row menu and its "＋".
var AddAgentUnder func(a *App, id string)

// TakeSubSeek is the in-program sub-agent whose card the conversation of
// parent is to show, once: OpenAgent asked for it.
func (a *App) TakeSubSeek(parent string) string {
	id := a.subSeek[parent]
	delete(a.subSeek, parent)
	return id
}

// IsHistory is a conversation that handed its work to another: the
// history of the one that took it over, not a row of a tree.
func IsHistory(a client.Agent) bool { return a.Role == client.RoleHistory || a.HandedTo != "" }

func parentOf(ag client.Agent) string {
	if ag.ParentID != "" {
		return ag.ParentID
	}
	return ag.Origin
}

func hasProject(ps []client.Project, id string) bool {
	for _, p := range ps {
		if p.ID == id {
			return true
		}
	}
	return false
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
	open := a.nav.opened[key]
	if !open && !a.nav.closed[key] && path[ag.ID] {
		open = true
	}
	if v.keep != nil {
		// Filtered: open where a row it keeps is under it.
		open = slices.ContainsFunc(ch, func(x client.Agent) bool { return v.keep[x.ID] })
	} else if !open && !a.nav.closed[key] && len(ch) > 0 {
		// A team opens by itself when something under it waits for the
		// person; otherwise it stays folded (its row speaks for it).
		for _, x := range descendants(ag.ID, kids) {
			if x.Status == client.StatusWaiting || pendingFor(w, x.ID) > 0 {
				open = true
			}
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
			// Folded, a row speaks for those under it too: how many, and
			// the most urgent state among them.
			folded := !open && len(ch) > 0
			all, worst := n, ag.Status
			var below []client.Agent
			if folded {
				below = descendants(ag.ID, kids)
				for _, x := range below {
					all += pendingFor(w, x.ID)
					if urgency(x.Status) > urgency(worst) {
						worst = x.Status
					}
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
			if folded && !row.Hovered() {
				Count(c, len(below)).Tooltip(T("{0} under it", len(below)))
			}
			switch {
			case all > 0:
				Badge(c, all, 16).Tooltip(T("Awaiting approval · {0}", all))
			case ag.Offline && !folded:
				Dot(c, k.Orange, 7) // its machine is away
			case folded:
				StatusDot(c, worst, 7)
			default:
				AgentDot(c, ag, 7) // an asleep member's quiet dot (cleanwt.go)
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
			for i, x := range shown {
				childBranch.last = i == len(shown)-1 && len(done) == 0
				a.agentRow(c, k, v, x, depth+1, childBranch)
			}
			if len(done) > 0 {
				a.finishedRow(c, k, v, ag.ID, done, depth+1, childBranch)
			}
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
		if urgency(y.Status) >= urgency(client.StatusRunning) || pendingFor(w, y.ID) > 0 {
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

// railFlyout is an icon of the rail opening a panel beside it.
func (a *App) railFlyout(c *ui.Context, k *Tokens, id, icon, label string, badge int, content func()) {
	open := a.nav.flyout == id
	b := ui.ButtonBase(c).Height(34).Radius(RItem).Center().Label(label).Tooltip(label)
	if open {
		b.Background(k.AccentSoft).TextColor(k.AccentInk)
	} else if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() {
		if open {
			IconFill(c, icon, 16)
		} else {
			Icon(c, icon, 16)
		}
		if badge > 0 {
			Badge(c, badge, 15).Absolute().Top(1).Right(2)
		}
	})
	if b.Clicked() {
		if open {
			a.nav.flyout = ""
		} else {
			a.nav.flyout = id
		}
	}
	shown := a.nav.flyout == id
	ui.PopoverBase(c, b, &shown, func(panel ui.Element) {
		// Beside the icon, clear of the rail's panel (frame.tsx .sidefly).
		panel.AttachTo(b, ui.AnchorTopRight, ui.AnchorTopLeft).Margin(-8, 0, 0, 6+InsetPx+2)
		Glass(c, panel.Width(280).MaxHeight(420).Padding(10, 8).Radius(RPanel).Gap(2)).Background(k.SheetBG.Alpha(.96)).Children(func() {
			if id == "projects" {
				a.projectHead(c, k)
				if a.nav.closed["s:projects"] {
					return
				}
			} else {
				SectLabel(c, label).Padding(0, 6, 6, 6)
			}
			Scroll(c).Shrink(1).Children(func() { ui.Column(c).Gap(2).Children(content) })
		})
	})
	if !shown && open {
		a.nav.flyout = ""
	}
}
