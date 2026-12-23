package nui

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// ProjectOf is the project an agent works in, through its task.
func ProjectOf(w *client.Workspace, ag client.Agent) string {
	for _, t := range w.Tasks {
		if t.ID == ag.TaskID {
			return t.ProjectID
		}
	}
	return ""
}

// pendingFor is how many items the agent has waiting for the person
// (Agent.Waiting: the snapshot's, client/states.go).
func pendingFor(w *client.Workspace, id string) int {
	for _, x := range w.Agents {
		if x.ID == id {
			return x.Waiting
		}
	}
	return 0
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
		// The Secretary Bot is the tree's own first row (secretaryRow), not
		// a team of a project.
		if !IsHistory(ag) && ag.Role != client.RoleSecretary {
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
			// Every conversation (search in their text, the archived ones,
			// importing): the page the sidebar's "Conversations" entry
			// was, now that the tree below is the conversations. The
			// filter box, open, has the row.
			if !a.nav.searching && a.nav.filter == "" {
				all := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().Shrink(0).TextColor(k.Text3).
					Label(T("All conversations")).Tooltip(T("All conversations: search their text, archived, import"))
				if all.Hovered() {
					all.Background(k.Hover).TextColor(k.Text)
				}
				all.Children(func() { Icon(c, "bubble.left.and.bubble.right", 11) })
				if all.Clicked() {
					a.Router.Push("/sessions")
				}
			}
		}
		b := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().TextColor(k.Text3).Label(T("Start agents in a project")).Tooltip(T("Start agents in a project"))
		if b.Hovered() {
			b.Background(k.Hover).TextColor(k.Text)
		}
		b.Children(func() { ui.Text(c, "＋").FontSize(13) })
		if b.Clicked() {
			a.OpenNew(NewAt{Anchor: b.Bounds()})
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
			case need[x.ID] || x.Shown() == client.StatusWaiting:
				return 2
			case client.Busy(x.State):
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
		if a.secretaryRow(c, k, w, cur, q) { // pinned above the projects
			shown++
		}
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
// Task, Codex's spawned agents): its conversation is read from its
// parent's program (OpenAgent), read-only.
func InProgram(ag client.Agent) bool { return ag.Role == client.RoleSubagent && ag.ParentID != "" }

// OpenAgent opens ag's conversation for a click on el (⌘-click: beside the
// one shown). An in-program sub-agent's opens as OpenAgent opens it.
func (a *App) OpenAgent(el ui.Element, ag client.Agent) {
	if InProgram(ag) {
		OpenAgent(a, ag, CmdClick(el))
		return
	}
	to := ag.ID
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
