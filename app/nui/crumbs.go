package nui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The lists of the top bar's path (项目 › 任务 › Agent): a click on a part
// shows who is around the conversation, without a panel that stays. The
// project lists its teams, the task its team's agents as a small tree,
// the agent the agents beside it and under it. A row opens its
// conversation; ⌘-click opens it beside.

func (a *App) crumbList(anchor ui.Element, cr crumb, open func() bool) {
	shown := ui.NewSignal(false)
	ui.Watch(open, func(on, _ bool) { shown.Set(on) })
	ui.Watch(shown.Get, func(on, was bool) {
		if was && !on && a.nav.crumb.Peek() == cr.list {
			a.nav.crumb.Set("")
		}
	})
	ui.PopoverBase(anchor, shown, func(panel ui.Element) {
		// Below the bar, clear of it: the anchor sits in the bar's middle.
		// As wide as its rows (not a set width), so that it stays clear
		// of the conversation header's buttons at the window's right.
		MenuGlass(panel).Style(s.Padding(6), s.Gap(1), s.MinWidth(220), s.MaxWidth(320), s.MaxHeight(460), s.Overflow(s.Scroll)).Label(cr.label)
		rows := PickList(a, func(w *client.Workspace) []crumbRow {
			switch cr.list {
			case "project":
				return a.projectRows(w, cr.id)
			case "team":
				return a.teamRows(w, cr.id)
			}
			return a.aroundRows(w, cr.id)
		})
		ui.For(rows, func(r crumbRow) string { return r.key() }, func(r crumbRow) { a.crumbRowView(r, func() { shown.Set(false) }) })
		var foot func(done func())
		switch w := a.ws.Peek(); {
		case cr.list == "project":
			foot = func(done func()) {
				crumbAction("board", T("Show on the team board"), func() { done(); a.Go("/board?project=" + cr.id) })
			}
		case cr.list == "agent":
			if ag, ok := agentIn(w, cr.id); ok && ui.Untrack(func() bool { return a.canAddUnder(NodeOfAgent(w, ag)) }) {
				foot = func(done func()) {
					crumbAction("plus", T("Add an agent under it…"), func() { done(); AddAgentUnder(a, cr.id, anchor.Bounds()) })
				}
			}
		}
		if foot != nil {
			ui.Box().Style(s.Height(1), s.NoShrink(true), s.Background(tokens.Hairline), s.Margin(4, 6))
			foot(func() { shown.Set(false) })
		}
	}, ui.Placement{Offset: (BarH-28)/2 + 6, EdgeMargin: popEdge})
}

func crumbAction(icon, label string, do func()) {
	ui.ButtonBase().Style(crumbLook, s.Padding(0, 8)).Label(label).Children(func() {
		Icon(icon, 14).Style(s.TextColor(tokens.Text2))
		ui.Text(label).Style(s.SingleLine(true))
	}).OnClick(do)
}

var crumbLook = s.Of(s.Height(30), s.Gap(8), s.Radius(RBtn-1), s.Justify(s.Start), s.MinWidth(0), s.NoShrink(true), s.FontSize(FSSm), s.Hover(s.Background(tokens.Hover)))

// crumbRow is a row of a path's list: a group's label (Head), a line of
// words (Note), or an agent.
type crumbRow struct {
	Head, Note, ID, Label string
	First, On             bool
	Icon, Program, State  string
	Depth, Below, Waiting int
	Mark                  StateKind
}

func (r crumbRow) key() string { return r.Head + "|" + r.Note + "|" + r.ID }

// crumbAgent is an agent's row: its program, its name, its state. With
// agents under it (below) it speaks for them too, as a folded row of the
// sidebar does: how many, their approvals, the most urgent state.
func (a *App) crumbAgent(w *client.Workspace, ag client.Agent, label string, depth int, below []client.Agent) crumbRow {
	head, cur := splitPath(a.Router.Path())
	r := crumbRow{ID: ag.ID, Label: label, On: head == "session" && cur == ag.ID, Icon: ag.Icon, Program: ag.ProgramName, Depth: depth, Below: len(below),
		Waiting: pendingFor(w, ag.ID), Mark: a.MarkOf(ag)}
	worst := ag.Shown()
	for _, x := range below {
		r.Waiting += pendingFor(w, x.ID)
		if urgency(x.Shown()) > urgency(worst) {
			worst = x.Shown()
		}
		r.Mark = max(r.Mark, a.MarkOf(x))
	}
	r.State = StatusText(worst)
	return r
}

// crumbRowView draws a row; an agent's opens its conversation (⌘-click
// beside) and closes the list.
func (a *App) crumbRowView(r crumbRow, done func()) {
	k := Tok()
	switch {
	case r.Head != "":
		l := SectLabel(r.Head).Style(s.Padding(6, 8, 4, 8))
		if !r.First {
			l.Style(s.Margin(4, 0, 0, 0))
		}
		return
	case r.Note != "":
		ui.Text(r.Note).Style(s.FontSize(FSSm), s.TextColor(k.Text3), s.Padding(4, 8))
		return
	}
	ui.ButtonBase().Style(crumbLook, s.Padding(0, 8, 0, float32(8+r.Depth*14)),
		s.When(r.On, s.Background(k.AccentSoft), s.TextColor(k.AccentInk), s.FontWeight(600), s.Hover(s.Background(k.AccentSoft)))).Label(r.Label).Tooltip(r.Label).Children(func() {
		Mark(r.Icon, r.Program, 16).Style(s.Radius(4))
		ui.Text(r.Label).Style(s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if r.Below > 0 {
			Count(r.Below).Tooltip(T("{0} under it", r.Below))
		}
		if r.Waiting > 0 {
			Badge(r.Waiting, 16).Tooltip(T("Awaiting approval · {0}", r.Waiting))
			return
		}
		ui.Text(r.State).Style(s.FontSize(FSXs), s.FontWeight(400), s.TextColor(k.Text3), s.SingleLine(true), s.NoShrink(true))
		StateMark(r.Mark, 7)
	}).OnClick(func() {
		done()
		a.openID(r.ID)
	})
}

// teamName is a team's root as the sidebar and the path lists name it:
// its task's title, unless the person renamed the agent (their name wins)
// or the task has no title of its own. The Hub names a task after its
// repository when it was given none, so a second conversation in a
// project read as another row named after the project: it says its agent
// instead.
func teamName(w *client.Workspace, ag client.Agent) string { return TeamName(w, ag) }

// TeamName is teamName for the pages (the board's trees say it too).
func TeamName(w *client.Workspace, ag client.Agent) string {
	name := RoleName(ag)
	if ag.Origin != "" || ag.NameSource == "user" {
		return name
	}
	title, project := "", ""
	for _, t := range w.Tasks {
		if t.ID == ag.TaskID {
			title = strings.TrimSpace(t.Title)
			for _, p := range w.Projects {
				if p.ID == t.ProjectID {
					project = p.Name
				}
			}
		}
	}
	if title != "" && !strings.EqualFold(title, project) {
		return title
	}
	return name
}

// projectRows: the project's teams.
func (a *App) projectRows(w *client.Workspace, pid string) []crumbRow {
	t := a.agentTree(w)
	rows := []crumbRow{{Head: T("Teams"), First: true}}
	for _, ag := range t.agents {
		if t.up(ag) == "" && ProjectOf(w, ag) == pid {
			rows = append(rows, a.crumbAgent(w, ag, teamName(w, ag), 0, descendants(ag.ID, t.kids)))
		}
	}
	if len(rows) == 1 {
		rows = append(rows, crumbRow{Note: T("No agents yet")})
	}
	return rows
}

// teamRows: the team of agent id as a small tree, its root first.
func (a *App) teamRows(w *client.Workspace, id string) []crumbRow {
	t := a.agentTree(w)
	ag, ok := t.byID[id]
	if !ok {
		return nil
	}
	for range 20 {
		up, ok := t.byID[t.up(ag)]
		if !ok {
			break
		}
		ag = up
	}
	rows := []crumbRow{{Head: teamName(w, ag), First: true}}
	var walk func(x client.Agent, depth int)
	walk = func(x client.Agent, depth int) {
		rows = append(rows, a.crumbAgent(w, x, RoleName(x), depth, nil))
		for _, y := range t.kids[x.ID] {
			if !y.Planned {
				walk(y, depth+1)
			}
		}
	}
	walk(ag, 0)
	return rows
}

// aroundRows: the agents beside agent id (under the same one) and under
// it.
func (a *App) aroundRows(w *client.Workspace, id string) []crumbRow {
	t := a.agentTree(w)
	ag, ok := t.byID[id]
	if !ok {
		return nil
	}
	var rows []crumbRow
	group := func(head string, ags []client.Agent) {
		first := true
		for _, x := range ags {
			if x.ID == id || x.Planned {
				continue
			}
			if first {
				rows = append(rows, crumbRow{Head: head, First: len(rows) == 0})
				first = false
			}
			rows = append(rows, a.crumbAgent(w, x, RoleName(x), 0, descendants(x.ID, t.kids)))
		}
	}
	if p := t.up(ag); p != "" {
		group(T("Beside it"), t.kids[p])
	}
	group(T("Under it"), t.kids[id])
	if len(rows) == 0 {
		rows = append(rows, crumbRow{Note: T("No other agents in this team")})
	}
	return rows
}
