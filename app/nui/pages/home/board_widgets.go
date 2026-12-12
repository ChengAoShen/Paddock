package home

import (
	"cmp"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board"
)

// The board's three views as widgets (PLAN-整修 2.3: a widget is the
// full page made small): the same code as the team board's, in its
// compact modes, every project at once.
func init() {
	boardRoute := func(view string) func(*client.Workspace) string {
		return func(*client.Workspace) string { return "/board?view=" + view }
	}
	nui.RegisterWidget(nui.WidgetDef{Kind: "orgchart", Title: func() string { return nui.T("Agent organization") },
		Route:  boardRoute("graph"),
		Height: canvasHeight,
		Body:   orgchart})
	nui.RegisterWidget(nui.WidgetDef{Kind: "timeline", Title: func() string { return nui.T("Timeline") },
		Route:  boardRoute("timeline"),
		Height: canvasHeight,
		Body: func(c *ui.Context, p *nui.Page, w *client.Workspace, _ nui.WidgetSize) {
			board.CompactTimeline(c, p, w, "", 6)
		}})
	nui.RegisterWidget(nui.WidgetDef{Kind: "board", Title: func() string { return nui.T("Board") },
		Route: boardRoute("columns"),
		Body: func(c *ui.Context, p *nui.Page, w *client.Workspace, _ nui.WidgetSize) {
			board.CompactColumns(c, p, w, "")
		}})
}

// orgchart is the busiest project's organization, its name above it and
// "+N projects" for the others with agents (all of them on the board).
func orgchart(c *ui.Context, p *nui.Page, w *client.Workspace, _ nui.WidgetSize) {
	project, others := busiestProject(w)
	if project.ID == "" {
		board.CompactGraph(c, p, w, "")
		return
	}
	k := nui.Tok(c)
	ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Shrink(0).Children(func() {
		nui.Icon(c, "folder", 13).TextColor(k.Text2)
		link(c, cmp.Or(project.Name, project.ID), "/board?project="+project.ID, p)
		ui.Spacer(c)
		switch {
		case others == 1:
			link(c, nui.T("+1 project"), "/board?view=graph", p)
		case others > 1:
			link(c, nui.T("+{0} projects", others), "/board?view=graph", p)
		}
	})
	ui.Column(c).Grow(1).MinHeight(0).MinWidth(0).Children(func() { board.CompactGraph(c, p, w, project.ID) })
}

// busiestProject is the project with the most that needs the person,
// then the most agents at work (the first, on a tie), and how many other
// projects have agents. No project with agents: none.
func busiestProject(w *client.Workspace) (client.Project, int) {
	taskProjects := tasksByProject(w)
	score := map[string]int{}
	agents := map[string]bool{}
	for _, a := range w.Agents {
		pid := taskProjects[a.TaskID]
		agents[pid] = true
		if active(a) {
			score[pid]++
		}
	}
	for _, it := range w.Attention {
		score[cmp.Or(it.ProjectID, taskProjects[it.TaskID])] += 100
	}
	best, with := -1, 0
	for i, pr := range w.Projects {
		if !agents[pr.ID] {
			continue
		}
		with++
		if best < 0 || score[pr.ID] > score[w.Projects[best].ID] {
			best = i
		}
	}
	if best < 0 {
		return client.Project{}, 0
	}
	return w.Projects[best], with - 1
}

// canvasHeight is how tall the graph and the timeline draw at a size.
func canvasHeight(size nui.WidgetSize) float32 {
	switch size {
	case nui.WidgetSmall:
		return 160
	case nui.WidgetLarge:
		return 420
	case nui.WidgetFull:
		return 480
	}
	return 280
}

// projectState is a project's state on the Overview, as a pill's words
// and tone: needs you, running, or quiet.
func projectState(w *client.Workspace, project string, taskProjects map[string]string) (string, nui.Tone, bool) {
	running := false
	for _, agent := range w.Agents {
		if taskProjects[agent.TaskID] == project && active(agent) {
			running = true
			break
		}
	}
	for _, item := range w.Attention {
		if cmp.Or(item.ProjectID, taskProjects[item.TaskID]) == project {
			return nui.T("Needs you"), nui.ToneWarn, running
		}
	}
	if running {
		return nui.T("Running"), nui.ToneOK, true
	}
	return nui.T("Quiet"), nui.ToneGray, false
}
