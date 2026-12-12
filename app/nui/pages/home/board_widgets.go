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
		Body: func(c *ui.Context, p *nui.Page, w *client.Workspace, _ nui.WidgetSize) {
			board.CompactGraph(c, p, w, "")
		}})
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
