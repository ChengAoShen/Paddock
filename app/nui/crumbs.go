package nui

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The lists of the top bar's path (项目 › 任务 › Agent): a click on a part
// shows who is around the conversation, without a panel that stays. The
// project lists its teams, the task its team's agents as a small tree,
// the agent the agents beside it and under it. A row opens its
// conversation; ⌘-click opens it beside.

func (a *App) crumbList(c *ui.Context, k *Tokens, anchor ui.Element, cr crumb) {
	if a.nav.crumb != cr.list {
		return
	}
	w := a.Workspace()
	open := true
	ui.PopoverBase(c, anchor, &open, func(panel ui.Element) {
		// Below the bar, clear of it: the anchor sits in the bar's middle.
		// As wide as its rows (not a set width), so that it stays clear
		// of the conversation header's buttons at the window's right.
		panel.MarginTop((BarH-28)/2 + 6).MinWidth(220).MaxWidth(320).MaxHeight(460)
		MenuGlass(c, panel.Padding(6).Gap(1)).Label(cr.label)
		Scroll(c).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Gap(1).Children(func() {
				switch cr.list {
				case "project":
					a.projectList(c, k, w, cr.id)
				case "team":
					a.teamList(c, k, w, cr.id)
				case "agent":
					a.aroundList(c, k, w, cr.id)
				}
			})
		})
	})
	if !open {
		a.nav.crumb = ""
	}
}

// listHead is a small label over a group of a path's list.
func listHead(c *ui.Context, label string, first bool) {
	l := SectLabel(c, label).Padding(6, 8, 4, 8)
	if !first {
		l.MarginTop(4)
	}
}

// listAgent is an agent's row in a path's list: its program, its name, its
// state; it opens the conversation (⌘-click beside) and closes the list.
func (a *App) listAgent(c *ui.Context, k *Tokens, w *client.Workspace, ag client.Agent, label string, depth int, below []client.Agent) {
	cur := ""
	if head, rest := splitPath(a.Router.Path()); head == "session" {
		cur = rest
	}
	row := ui.ButtonBase(c.Key("l:"+ag.ID)).Height(30).Padding(0, 8, 0, float32(8+depth*14)).Gap(8).Radius(RBtn - 1).
		Justify(ui.Start).MinWidth(0).Label(label).Tooltip(label)
	on := ag.ID == cur
	switch {
	case on:
		row.Background(k.AccentSoft).TextColor(k.AccentInk)
	case row.Hovered():
		row.Background(k.Hover)
	}
	row.Children(func() {
		Mark(c, ag.Icon, ag.ProgramName, 16).Radius(4)
		t := ui.Text(c, label).FontSize(FSSm).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if on {
			t.FontWeight(600)
		}
		// A row with agents under it speaks for them too, as a folded row
		// of the sidebar does: how many, their approvals, the most urgent
		// state.
		n, worst := pendingFor(w, ag.ID), ag.Status
		for _, x := range below {
			n += pendingFor(w, x.ID)
			if urgency(x.Status) > urgency(worst) {
				worst = x.Status
			}
		}
		if len(below) > 0 {
			Count(c, len(below)).Tooltip(T("{0} under it", len(below)))
		}
		if n > 0 {
			Badge(c, n, 16).Tooltip(T("Awaiting approval · {0}", n))
			return
		}
		ui.Text(c, StatusText(worst)).FontSize(FSXs).TextColor(k.Text3).SingleLine().Shrink(0)
		if worst != ag.Status {
			StatusDot(c, worst, 7)
			return
		}
		AgentDot(c, ag, 7)
	})
	if row.Clicked() {
		a.nav.crumb = ""
		a.OpenAgent(row, ag)
	}
}

// teamName is a team's root as the sidebar and the path lists name it:
// its task's title, unless the person renamed the agent (their name wins)
// or the task has no title of its own. The Hub names a task after its
// repository when it was given none, so a second conversation in a
// project read as another row named after the project: it says its agent
// and when it started instead.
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
	if ag.Started.IsZero() {
		return name
	}
	at := Clock(ag.Started)
	if y, m, d := ag.Started.Local().Date(); !sameDay(y, m, d, time.Now().Local()) {
		at = ag.Started.Local().Format("1/2 ") + at
	}
	return name + " · " + T("started {0}", at)
}

func sameDay(y int, m time.Month, d int, t time.Time) bool {
	ty, tm, td := t.Date()
	return y == ty && m == tm && d == td
}

// projectList: the project's teams, then its board.
func (a *App) projectList(c *ui.Context, k *Tokens, w *client.Workspace, pid string) {
	t := a.agentTree(w)
	listHead(c, T("Teams"), true)
	n := 0
	for _, ag := range t.agents {
		if t.up(ag) != "" || ProjectOf(w, ag) != pid {
			continue
		}
		n++
		a.listAgent(c, k, w, ag, teamName(w, ag), 0, descendants(ag.ID, t.kids))
	}
	if n == 0 {
		ui.Text(c, T("No agents yet")).FontSize(FSSm).TextColor(k.Text3).Padding(4, 8)
	}
	ui.Box(c).Height(1).Background(k.Hairline).Margin(4, 6)
	b := ui.ButtonBase(c).Height(30).Padding(0, 8).Gap(8).Radius(RBtn - 1).Justify(ui.Start).Label(T("Show on the team board"))
	if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() {
		Icon(c, "board", 14).TextColor(k.Text2)
		ui.Text(c, T("Show on the team board")).FontSize(FSSm).SingleLine()
	})
	if b.Clicked() {
		a.nav.crumb = ""
		a.Go("/board?project=" + pid)
	}
}

// teamList: the team of agent id as a small tree, its root first.
func (a *App) teamList(c *ui.Context, k *Tokens, w *client.Workspace, id string) {
	t := a.agentTree(w)
	ag, ok := t.byID[id]
	if !ok {
		return
	}
	for i := 0; i < 20; i++ {
		up, ok := t.byID[t.up(ag)]
		if !ok {
			break
		}
		ag = up
	}
	var walk func(x client.Agent, depth int)
	walk = func(x client.Agent, depth int) {
		a.listAgent(c, k, w, x, RoleName(x), depth, nil)
		for _, y := range t.kids[x.ID] {
			if !y.Planned {
				walk(y, depth+1)
			}
		}
	}
	listHead(c, teamName(w, ag), true)
	walk(ag, 0)
}

// aroundList: the agents beside agent id (under the same one) and under
// it, and adding one under it.
func (a *App) aroundList(c *ui.Context, k *Tokens, w *client.Workspace, id string) {
	t := a.agentTree(w)
	ag, ok := t.byID[id]
	if !ok {
		return
	}
	var beside, under []client.Agent
	if p := t.up(ag); p != "" {
		for _, x := range t.kids[p] {
			if x.ID != id && !x.Planned {
				beside = append(beside, x)
			}
		}
	}
	for _, x := range t.kids[id] {
		if !x.Planned {
			under = append(under, x)
		}
	}
	first := true
	if len(beside) > 0 {
		listHead(c, T("Beside it"), first)
		first = false
		for _, x := range beside {
			a.listAgent(c, k, w, x, RoleName(x), 0, descendants(x.ID, t.kids))
		}
	}
	if len(under) > 0 {
		listHead(c, T("Under it"), first)
		first = false
		for _, x := range under {
			a.listAgent(c, k, w, x, RoleName(x), 0, descendants(x.ID, t.kids))
		}
	}
	if first {
		ui.Text(c, T("No other agents in this team")).FontSize(FSSm).TextColor(k.Text3).Padding(6, 8)
	}
	if node := NodeOfAgent(w, ag); AddAgentUnder != nil && a.canAddUnder(node) {
		ui.Box(c).Height(1).Background(k.Hairline).Margin(4, 6)
		b := ui.ButtonBase(c).Height(30).Padding(0, 8).Gap(8).Radius(RBtn - 1).Justify(ui.Start).Label(T("Add an agent under it…"))
		if b.Hovered() {
			b.Background(k.Hover)
		}
		b.Children(func() {
			ui.Text(c, "＋").FontSize(13).TextColor(k.Text2)
			ui.Text(c, T("Add an agent under it…")).FontSize(FSSm).SingleLine()
		})
		if b.Clicked() {
			a.nav.crumb = ""
			AddAgentUnder(a, id)
		}
	}
}
