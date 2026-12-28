package nui

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The project tree as rows: project → its agent forest, one tree per agent
// started in it, with workers, sub-agents and forks under the agent they
// came from. treeRows makes the list of rows from the workspace, what is
// open, the filter and the conversation shown; projectTree draws them,
// keyed, so that a workspace read changes only what it changed, and the
// place scrolled to, the focus and an open menu stay.

type rowKind int

const (
	rowSecretary rowKind = iota
	rowProject
	rowProjectMark // a line under a project: its folder is gone
	rowEmpty       // "No agents yet"
	rowAgent
	rowPlanned  // a teammate the lead has not started yet
	rowSplit    // "Split out →" to a tree split out of the agent above
	rowSubs     // "Explore ×5": same-named sub-agents of its program
	rowFinished // "3 finished"
	rowNoMatch
)

// treeRow is a row of the tree, as it shows.
type treeRow struct {
	Key  string
	Kind rowKind
	// ID is the project's, the agent's, or the agent whose sub-agents or
	// finished members it stands for.
	ID            string
	Name, Tip     string
	Icon, Program string
	Fold          string // its key among the folds; "" with nothing under it
	On, Open      bool
	Waiting       int // approvals waiting, its folded rows' too
	WaitTip       string
	Mark          StateKind
	Away          bool // its machine is offline
	CanAdd        bool
	Gap           bool // the room above a project
	Flow          flowBadge

	// Its place in the tree: Depth sets its indent; the line of its level
	// joins it (ends at it when Last); Lines are the levels above whose
	// lines pass it, a bit each.
	Depth, Level int
	Last         bool
	Lines        uint32
}

func (r *treeRow) indent() float32 { return float32(6 + r.Depth*14) }

func (r *treeRow) height() float32 {
	switch r.Kind {
	case rowSecretary, rowProject:
		return 30
	case rowFinished:
		return 26
	case rowSplit:
		return 22
	}
	return 28
}

// levelX is where the line of a level stands.
func levelX(level int) float32 {
	if level <= 1 {
		return 10
	}
	return float32(14 * level)
}

// treeRows are the tree's rows now. Followed where a memo calls it.
func (a *App) treeRows(w *client.Workspace) []treeRow {
	t := a.agentTree(w)
	need := a.needsYou()
	unread := a.unreadMap()
	mark := func(ag client.Agent) StateKind { return markOf(ag, unread[ag.ID]) }
	head, cur := splitPath(a.Router.Path())
	if head != "session" {
		cur = ""
	}
	q := strings.ToLower(strings.TrimSpace(a.nav.filter.Get()))
	path := t.pathTo(cur)
	var filter []string
	if head == "board" {
		filter = projectFilter(a.Router.Query("project"))
	}
	var rows []treeRow
	if r, ok := a.secretaryTreeRow(w, cur, q); ok { // pinned above the projects
		rows = append(rows, r)
	}
	for _, p := range a.placedProjects(w, t) {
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
		a.sortTeams(roots, t, need)
		// The filter keeps the rows it matches and those above them.
		var keep map[string]bool
		if q != "" && !strings.Contains(strings.ToLower(p.Name), q) {
			keep = map[string]bool{}
			for _, ag := range all {
				if !strings.Contains(strings.ToLower(a.rowWords(w, ag)), q) {
					continue
				}
				for x, i := ag, 0; i < 20; i++ {
					keep[x.ID] = true
					u, ok := t.byID[t.up(x)]
					if !ok {
						break
					}
					x = u
				}
			}
			if len(keep) == 0 {
				continue
			}
			roots = slices.DeleteFunc(roots, func(ag client.Agent) bool { return !keep[ag.ID] })
		}
		key := "p:" + p.ID
		r := treeRow{Key: key, Kind: rowProject, ID: p.ID, Name: p.Name, Tip: p.Path, Fold: key, Gap: len(rows) > 0,
			On: len(filter) == 1 && filter[0] == p.ID, Open: keep != nil || !a.nav.closed(key), CanAdd: p.ID != "" && !p.NoNewWork()}
		// What the board's badge counts, of this project's.
		r.Waiting = client.NeedsYouIn(w, slices.DeleteFunc(slices.Clone(w.Agents), func(ag client.Agent) bool {
			return ProjectOf(w, ag) != p.ID && !(p.ID == "" && !hasProject(w.Projects, ProjectOf(w, ag)))
		}))
		r.WaitTip = T("Needs your attention · {0}", r.Waiting)
		at := len(rows)
		rows = append(rows, r)
		if m := ProjectMark(p); m != "" {
			rows = append(rows, treeRow{Key: "mark:" + p.ID, Kind: rowProjectMark, Name: m, Tip: p.Path})
		}
		if !r.Open {
			// Folded, it says that something in it works.
			if slices.ContainsFunc(all, func(ag client.Agent) bool { return mark(ag) == MarkWorking }) {
				rows[at].Mark = MarkWorking
			}
			continue
		}
		if len(roots) == 0 {
			rows = append(rows, treeRow{Key: "empty:" + p.ID, Kind: rowEmpty})
			continue
		}
		b := treeBuild{a: a, w: w, t: t, cur: cur, path: path, keep: keep, mark: mark, rows: rows}
		for i, ag := range roots {
			b.agent(ag, 1, 1, i == len(roots)-1, 0)
		}
		rows = b.rows
	}
	if q != "" && len(rows) == 0 {
		rows = append(rows, treeRow{Key: "none", Kind: rowNoMatch, Name: strings.TrimSpace(a.nav.filter.Get())})
	}
	return rows
}

// pathTo is the conversation cur and the rows above it.
func (t *agentTree) pathTo(cur string) map[string]bool {
	path := map[string]bool{}
	x, ok := t.byID[cur]
	if !ok {
		return path
	}
	path[cur] = true
	for range 20 {
		p := t.up(x)
		if p == "" || path[p] {
			break
		}
		path[p] = true
		x = t.byID[p]
	}
	return path
}

// placedProjects are the projects in the tree's order: each keeps the
// place it was first seen at (the Hub lists them by the session that moved
// last, which reordered them as agents worked), and one that comes later
// goes on top, as it is the newest. Agents of no listed project come last,
// under "Other".
func (a *App) placedProjects(w *client.Workspace, t *agentTree) []client.Project {
	projects := slices.Clone(w.Projects)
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
	slices.SortStableFunc(projects, func(x, y client.Project) int {
		return a.nav.order["p:"+y.ID].at.Compare(a.nav.order["p:"+x.ID].at)
	})
	for _, ag := range t.agents {
		if t.up(ag) == "" && !hasProject(w.Projects, ProjectOf(w, ag)) {
			return append(projects, client.Project{Name: T("Other")})
		}
	}
	return projects
}

// sortTeams orders a project's teams: those that need the person first,
// then those at work, then the latest; a team moves only when its class
// changes (placed).
func (a *App) sortTeams(roots []client.Agent, t *agentTree, need map[string]bool) {
	place := make(map[string]rowOrder, len(roots))
	for _, r := range roots {
		class := 0
		for _, x := range append(descendants(r.ID, t.kids), r) {
			if need[x.ID] || x.Shown() == client.StatusWaiting {
				class = 2
				break
			}
			if client.Busy(x.State) {
				class = 1
			}
		}
		place[r.ID] = a.placed(r.ID, class, r.Updated)
	}
	slices.SortStableFunc(roots, func(x, y client.Agent) int {
		px, py := place[x.ID], place[y.ID]
		return cmp.Or(cmp.Compare(py.class, px.class), py.at.Compare(px.at), strings.Compare(x.ID, y.ID))
	})
}

// taskTitle is the title of task id: what its lead works on.
func taskTitle(w *client.Workspace, id string) string {
	for _, t := range w.Tasks {
		if t.ID == id {
			return t.Title
		}
	}
	return ""
}

// treeBuild makes the rows of one project's agents.
type treeBuild struct {
	a    *App
	w    *client.Workspace
	t    *agentTree
	cur  string
	path map[string]bool // the conversation shown and the rows above it
	keep map[string]bool // with a filter: the rows it keeps (nil: all)
	mark func(client.Agent) StateKind
	rows []treeRow
}

func (b *treeBuild) agent(ag client.Agent, depth, level int, last bool, lines uint32) {
	w, ch := b.w, b.t.kids[ag.ID]
	r := treeRow{Key: "a:" + ag.ID, Kind: rowAgent, ID: ag.ID, Name: RoleName(ag), Icon: ag.Icon, Program: ag.ProgramName,
		Depth: depth, Level: level, Last: last, Lines: lines}
	if ag.Planned {
		// A placeholder: no conversation to open yet.
		r.Key, r.Kind = "planned:"+b.t.up(ag)+":"+ag.ID+ag.Name, rowPlanned
		b.rows = append(b.rows, r)
		return
	}
	if depth == 1 {
		r.Tip = taskTitle(w, ag.TaskID) // what it is about; its name says who
	}
	if ag.Origin != "" {
		r.Name = "⑂ " + r.Name
	}
	if len(ch) > 0 {
		r.Fold = r.Key
		r.Open = b.a.nav.opened(r.Key) || b.a.nav.autoOpen(b.t, ag, b.path)
		if b.keep != nil { // filtered: open where a row it keeps is under it
			r.Open = slices.ContainsFunc(ch, func(x client.Agent) bool { return b.keep[x.ID] })
		}
	}
	r.On = b.cur == ag.ID
	r.CanAdd = b.a.canAddUnder(NodeOfAgent(w, ag))
	// Folded, a row speaks for those under it too: the approvals, and the
	// most urgent state among them.
	r.Waiting, r.Mark, r.Away = pendingFor(w, ag.ID), b.mark(ag), ag.Offline
	if !r.Open && len(ch) > 0 {
		r.Away = false
		for _, x := range descendants(ag.ID, b.t.kids) {
			r.Waiting += pendingFor(w, x.ID)
			r.Mark = max(r.Mark, b.mark(x))
		}
	}
	r.WaitTip = T("Awaiting approval · {0}", r.Waiting)
	if depth == 1 && ag.Origin == "" {
		r.Flow = flowOf(w, ag.TaskID)
	}
	b.rows = append(b.rows, r)
	under := lines
	if !last {
		under |= 1 << level
	}
	for _, l := range splitLinks(w, ag.ID) {
		b.rows = append(b.rows, treeRow{Key: "split:" + l.id, Kind: rowSplit, ID: l.id, Name: l.label, Depth: depth + 1, Lines: under})
	}
	if !r.Open {
		return
	}
	// Finished and asleep members fold into one quiet row.
	var shown, done []client.Agent
	for _, x := range ch {
		if finished(w, x, b.t.kids) && !b.path[x.ID] {
			done = append(done, x)
		} else {
			shown = append(shown, x)
		}
	}
	if len(done) < 2 {
		shown, done = ch, nil
	}
	if b.keep != nil {
		shown, done = slices.DeleteFunc(slices.Clone(ch), func(ag client.Agent) bool { return !b.keep[ag.ID] }), nil
	}
	rows := foldSubs(shown)
	for i, group := range rows {
		last := i == len(rows)-1 && len(done) == 0
		if len(group) > 1 {
			b.subs(ag.ID, group, depth+2, level+1, last, under)
		} else {
			b.agent(group[0], depth+1, level+1, last, under)
		}
	}
	if len(done) == 0 {
		return
	}
	// It opens them, and remembers it.
	key := "f:" + ag.ID
	open := b.a.nav.opened(key)
	b.rows = append(b.rows, treeRow{Key: key, Kind: rowFinished, ID: ag.ID, Fold: key, Name: T("{0} finished", len(done)), Open: open,
		Depth: depth + 1, Level: level + 1, Last: !open, Lines: under})
	if open {
		for i, x := range done {
			b.agent(x, depth+1, level+1, i == len(done)-1, under)
		}
	}
}

// subs is one quiet row for the same-named sub-agents a member's program
// spawned ("Explore ×5"), a level further in: their program, the most
// urgent state among them and their approvals. It opens the most urgent
// (then latest) one. No "＋" and no menu: they are the program's.
func (b *treeBuild) subs(parent string, subs []client.Agent, depth, level int, last bool, lines uint32) {
	pick := subs[0]
	r := treeRow{Key: "subs:" + parent + ":" + pick.Name, Kind: rowSubs, Name: T("{0} ×{1}", RoleName(pick), len(subs)), Icon: pick.Icon, Program: pick.ProgramName,
		Depth: depth, Level: level, Last: last, Lines: lines}
	for _, x := range subs {
		r.Waiting += pendingFor(b.w, x.ID)
		if ux, up := urgency(x.Shown()), urgency(pick.Shown()); ux > up || (ux == up && x.Updated.After(pick.Updated)) {
			pick = x
		}
		r.On = r.On || b.cur == x.ID
	}
	r.ID, r.Mark, r.WaitTip = pick.ID, MarkOfStatus(pick.Shown()), T("Awaiting approval · {0}", r.Waiting)
	b.rows = append(b.rows, r)
}

// autoOpen: a row opens by itself only on the way to the conversation
// shown (it and the rows above it) or when something under it waits for
// the person, and then it stays open until the person folds it
// (keepOpened). It used to fold again as the person moved on or the wait
// ended, so the same row was open one time and folded the next.
func (n *navState) autoOpen(t *agentTree, ag client.Agent, path map[string]bool) bool {
	if n.closed("a:" + ag.ID) {
		return false
	}
	if path[ag.ID] {
		return true
	}
	return slices.ContainsFunc(descendants(ag.ID, t.kids), func(x client.Agent) bool {
		return x.Shown() == client.StatusWaiting || path[x.ID]
	})
}

// keepOpened remembers, while the component calling it lasts, the rows
// that opened by themselves.
func (a *App) keepOpened() {
	ui.WatchFunc(func() []string {
		w := a.Workspace()
		if w == nil {
			return nil
		}
		t := a.agentTree(w)
		_, cur := splitPath(a.Router.Path())
		path := t.pathTo(cur)
		var keys []string
		for _, ag := range t.agents {
			if len(t.kids[ag.ID]) > 0 && !a.nav.opened("a:"+ag.ID) && a.nav.autoOpen(t, ag, path) {
				keys = append(keys, "a:"+ag.ID)
			}
		}
		return keys
	}, func(keys, _ []string) {
		if len(keys) > 0 {
			a.nav.setFolds(func(f map[string]bool) {
				for _, k := range keys {
					f[k] = true
				}
			})
		}
	}, slices.Equal[[]string])
}

// ── The rows' look ──────────────────────────────────────────

// projectTree draws the tree.
func (a *App) projectTree() {
	a.keepOpened()
	rows := ui.NewMemoFunc(func() []treeRow {
		if w := a.Workspace(); w != nil {
			return a.treeRows(w)
		}
		return nil
	}, slices.Equal[[]treeRow])
	ui.Column().OnHover(a.nav.overTree.Set).Children(func() {
		ui.ForStore(rows, func(r treeRow) string { return r.Key }, a.treeRowView)
	})
	ui.OnCleanup(func() { a.nav.overTree.Set(false) })
}

// allConversations is the row under the tree, in view however long that
// is: the page of every conversation
// (search in their text, the archived ones, importing).
func (a *App) allConversations() {
	k := Tok()
	on := func() bool { head, _ := splitPath(a.Router.Path()); return head == "sessions" }
	ui.ButtonBase().Style(navRowLook, style.Height(28), style.Padding(0, 8, 0, 22), style.Margin(4, 0, 0, 0), style.TextColor(k.Text2), style.NoShrink(true), style.Hover(style.Background(k.Hover)),
		style.When(on, style.Background(k.AccentSoft), style.TextColor(k.AccentInk), style.Hover(style.Background(k.AccentSoft)))).
		Label(T("All conversations")).Tooltip(T("All conversations: search their text, archived, import")).Children(func() {
		Icon("bubble.left.and.bubble.right", 13)
		ui.Text(T("All conversations")).Style(style.SingleLine(true))
	}).OnClick(func() { a.Go("/sessions") })
}

var (
	navRowLook = style.Of(style.Gap(6), style.Radius(RItem), style.Justify(style.Start), style.MinWidth(0), style.FontSize(FSSm))
	smallBtn   = style.Of(style.Width(16), style.Height(16), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
		style.TextColor(tokens.Text3), style.Hover(style.Background(tokens.Hover), style.TextColor(tokens.Text)))
	// onHover hides a row's button until the pointer or the keys are on
	// the row: it takes no room meanwhile, and stays built (its menu is
	// attached to it).
	onHover = style.Of(style.Opacity(0), style.Width(0), style.Margin(0, 0, 0, -6), style.Overflow(style.Clip))
	onRow   = style.Of(style.Opacity(1), style.Width(18), style.Margin(0))
	guide   = tokens.SheetBG.Mix(tokens.Text3, .25)
)

func (a *App) treeRowView(r *ui.Store[treeRow]) {
	k := Tok()
	first := r.Peek()
	kind := first.Kind
	str := func(fn func(r *treeRow) string) *ui.Memo[string] {
		return r.Select(func(r *treeRow) string { return fn(r) })
	}
	is := func(fn func(r *treeRow) bool) *ui.Memo[bool] { return r.Select(func(r *treeRow) bool { return fn(r) }) }
	name, tip := str(func(r *treeRow) string { return r.Name }), str(func(r *treeRow) string { return r.Tip })
	switch kind {
	case rowProjectMark:
		ui.Text(name).Style(style.FontSize(FSXs), style.TextColor(k.Orange), style.SingleLine(true), style.Padding(0, 8, 2, 39)).Tooltip(tip)
		return
	case rowEmpty:
		ui.Text(T("No agents yet")).Style(style.FontSize(FSXs), style.TextColor(k.Text3), style.Padding(2, 0, 4, 40))
		return
	case rowNoMatch:
		ui.Text(func() string { return T("Nothing matches “{0}”", name.Get()) }).Style(style.FontSize(FSXs), style.TextColor(k.Text3), style.Padding(4, 10))
		return
	case rowSecretary:
		a.secretaryRow(r)
		return
	}
	on := is(func(r *treeRow) bool { return r.On })
	waiting := r.Select(func(r *treeRow) int { return r.Waiting })
	fold := func() {
		x := r.Peek()
		a.nav.setFold(x.Fold, !x.Open)
	}
	row := ui.ButtonBase().Group().Style(navRowLook, style.Height(first.height()))
	badge := func() ui.Element {
		return Badge(waiting, 16).Tooltip(str(func(r *treeRow) string { return r.WaitTip }))
	}
	twist := func() {
		twisty(is(func(r *treeRow) bool { return r.Fold != "" }), is(func(r *treeRow) bool { return r.Open }), func() string {
			if x := r.Get(); x.Kind == rowFinished {
				return x.Name
			} else if x.Open {
				return T("Collapse")
			}
			return T("Expand")
		}, fold)
	}
	add := func(tip string, do func(el ui.Element)) {
		can := is(func(r *treeRow) bool { return r.CanAdd && r.Waiting == 0 })
		ui.Show(can, func() {
			var b ui.Element
			b = ui.ButtonBase().Style(smallBtn, onHover, style.GroupHover(onRow), style.GroupFocusWithin(onRow)).Label(tip).Tooltip(tip).
				Children(func() { ui.Text("＋").Style(style.FontSize(13)) }).OnClick(func() { do(b) })
		})
	}
	mark := func() {
		ui.Show(func() bool { return waiting.Get() > 0 }, func() { badge() }, func() {
			ui.DynamicOn(func() StateKind {
				if x := r.Get(); !x.Away {
					return x.Mark
				}
				return -1
			}, func(m StateKind) {
				if m < 0 {
					Dot(k.Orange, 7) // its machine is away
					return
				}
				StateMark(m, 7)
			})
		})
	}
	if kind == rowProject {
		row.Style(style.Padding(0, 8, 0, 2), style.Hover(style.Background(k.Hover)), style.FontSize(FSXs), style.FontWeight(500),
			style.When(on, style.Background(k.AccentSoft), style.TextColor(k.AccentInk), style.FontWeight(600), style.Hover(style.Background(k.AccentSoft))),
			style.When(is(func(r *treeRow) bool { return r.Gap }), style.Margin(2, 0, 0, 0))).Tooltip(tip)
		id := r.Peek().ID
		if id != "" {
			ContextMenu(row, a.projectMenuOf(id))
		}
		row.Children(func() {
			twist()
			Icon("folder", 15)
			ui.Text(name).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			add(T("Start agents in this project"), func(b ui.Element) { a.OpenNew(NewAt{Project: id, Anchor: b.Bounds()}) })
			// No count of members: a number on every row said nothing the
			// person acts on; only what waits for them is counted.
			if id != "" {
				a.rowMenuButton(a.projectMenuOf(id))
			}
			mark()
		}).OnClick(func() {
			if id == "" {
				a.Go("/board")
			} else {
				a.Go("/board?project=" + id)
			}
		})
		return
	}

	// The rows under a project, joined by the tree's lines. The fill is
	// inset to the row's own place, its whole width taking the pointer.
	indent := r.Select(func(r *treeRow) float32 { return r.indent() })
	row.Style(style.Padding(func() style.Edges { return style.Pad(0, 8, 0, indent.Get()) }), style.When(on, style.TextColor(k.AccentInk)))
	row.Draw(func(p *ui.Painter, box ui.Rect) {
		x := r.Peek()
		x.drawLines(p, box)
		fill := ui.Rect{X: box.X + x.indent(), Y: box.Y, W: box.W - x.indent(), H: box.H}
		switch {
		case fill.W <= 0:
		case x.On:
			p.Fill(fill, k.AccentSoft, RItem)
		case p.Hovered() && x.Kind != rowPlanned:
			p.Fill(fill, k.Hover, RItem)
		}
	})
	type place struct {
		depth, level int
		last, on     bool
		lines        uint32
	}
	ui.Watch(func() place { x := r.Get(); return place{x.Depth, x.Level, x.Last, x.On, x.Lines} }, func(place, place) { row.Repaint() })
	row.OnHover(func(bool) { row.Repaint() })
	logo := func() {
		ui.DynamicOn(func() [2]string { x := r.Get(); return [2]string{x.Icon, x.Program} }, func(m [2]string) {
			Mark(m[0], m[1], 16).Style(style.Radius(4))
		})
	}
	label := func() ui.Element {
		return ui.Text(name).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.When(on, style.FontWeight(600)))
	}
	id := r.Peek().ID
	switch kind {
	case rowPlanned:
		text := func() string { x := r.Get(); return x.Name + " · " + x.Program }
		row.Style(style.Opacity(.55), style.Padding(func() style.Edges { return style.Pad(0, 8, 0, indent.Get()+22) })).
			Tooltip(T(client.NotStartedYet)).Label(func() string { return name.Get() + " · " + T(client.NotStartedYet) }).Children(func() {
			logo()
			ui.Text(text).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			ui.Text(T("Planned")).Style(style.FontSize(FSXs), style.TextColor(k.Text3), style.NoShrink(true))
		})
	case rowSplit:
		row.Style(style.Gap(5), style.TextColor(k.Text3), style.FontSize(FSXs), style.Hover(style.TextColor(k.AccentInk))).Tooltip(T("Split out into its own tree")).Children(func() {
			Icon("cut", 11)
			ui.Text(name).Style(style.SingleLine(true), style.Shrink(1))
		}).OnClick(func() { a.Go("/session/" + id) })
	case rowFinished:
		row.Style(style.TextColor(k.Text3), style.FontSize(FSXs), style.Hover(style.TextColor(k.Text2))).Label(name).Children(func() {
			twist()
			label()
		}).OnClick(fold)
	case rowSubs:
		row.Label(name).Children(func() {
			twist() // its empty place, as on every other leaf
			logo()
			label()
			mark()
		}).OnClick(func() { a.openID(r.Peek().ID) })
	case rowAgent:
		menu := a.nodeMenuOf(id)
		ContextMenu(row.Label(name).Tooltip(tip), menu)
		a.hoverCard(row, id, treeCardPlace)
		row.Children(func() {
			twist()
			logo()
			label()
			a.treeFlow(r.Field(func(r *treeRow) *flowBadge { return &r.Flow }))
			// No mark for the permission mode here: beside the state's dot
			// a gold diamond on most rows read as noise (the mode shows on
			// the conversation's composer).
			add(T("Add an agent under it…"), func(b ui.Element) { AddAgentUnder(a, id, b.Bounds()) })
			a.rowMenuButton(menu)
			mark()
		}).OnClick(func() { a.openID(id) })
		// The conversation shown is in view whenever the route changes.
		ui.Watch(func() string {
			if on.Get() {
				return a.Router.Path()
			}
			return ""
		}, func(path, _ string) {
			if path != "" && a.nav.revealed != path {
				a.nav.revealed = path
				ui.Current().After(0, func() { row.ScrollIntoView(ui.ScrollIntoViewOptions{}) })
			}
		})
	}
}

// drawLines draws the tree's lines through a row's box.
func (r *treeRow) drawLines(p *ui.Painter, box ui.Rect) {
	for l := 1; l < 32; l++ {
		if r.Lines&(1<<l) != 0 {
			p.Fill(ui.Rect{X: box.X + levelX(l), Y: box.Y, W: 1, H: box.H}, guide, 0)
		}
	}
	if r.Level == 0 {
		return
	}
	x, mid := levelX(r.Level), box.H/2
	h := box.H
	if r.Last {
		h = mid
	}
	p.Fill(ui.Rect{X: box.X + x, Y: box.Y, W: 1, H: h}, guide, 0)
	p.Fill(ui.Rect{X: box.X + x, Y: box.Y + mid - 1, W: r.indent() - x - 1, H: 1}, guide, 0)
}

// twisty is the small open/close arrow of a tree row (.tw); empty room
// when the row has nothing under it.
func twisty(has, open *ui.Memo[bool], label func() string, flip func()) {
	ui.Show(has.Get, func() {
		ui.ButtonBase().Style(smallBtn).Label(label).Children(func() {
			Icon(chevron(open.Get), 10)
		}).OnClick(flip)
	}, func() {
		ui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true))
	})
}

// chevron is the arrow of what opens in place.
func chevron(open func() bool) func() string {
	return func() string {
		if open() {
			return "chevron.down"
		}
		return "chevron.right"
	}
}

// rowMenuButton is a row's "…", which shows as the pointer or the keys are
// on the row, and while its menu is open.
func (a *App) rowMenuButton(build func(m *Menu)) {
	open := ui.NewSignal(false)
	MenuButton(MoreButton(18).Style(onHover, style.GroupHover(onRow), style.GroupFocusWithin(onRow), style.When(open, onRow)), build, MenuOpts{Open: open})
}

// MoreButton is a "…" button of a side (18 in the tree, 24 in a list): give
// it its menu (MenuButton).
func MoreButton(size float32) ui.Element {
	k := Tok()
	return ui.ButtonBase().Style(style.Width(size), style.Height(size), style.Radius(RBtn-2), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
		style.TextColor(k.Text3), style.Hover(style.Background(k.Hover), style.TextColor(k.Text))).
		Label(T("More")).Tooltip(T("More")).Children(func() { Icon("more", size*0.7) })
}

// agentNow is agent id as the workspace has it now.
func (a *App) agentNow(id string) (client.Agent, bool) { return agentIn(a.Workspace(), id) }

// openID opens agent id's conversation for a click (OpenAgent).
func (a *App) openID(id string) {
	if ag, ok := a.agentNow(id); ok {
		a.OpenAgent(ag)
	}
}

// nodeMenuOf is NodeMenu of agent id as it is when the menu opens.
func (a *App) nodeMenuOf(id string) func(m *Menu) {
	return func(m *Menu) {
		if ag, ok := a.agentNow(id); ok {
			a.NodeMenu(NodeOfAgent(a.Workspace(), ag))(m)
		}
	}
}

// ── What the rows are made of ───────────────────────────────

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
