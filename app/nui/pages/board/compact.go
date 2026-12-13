package board

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/graph"
)

// The board's compact timeline, for the overview's widget: the same code
// as the board's own view, with no toolbar, sized to the box it is put
// in. It keeps no state of the board's (range, zoom) and takes no keys or
// wheel of its own: the overview scrolls the page. project "" is every
// project.

// compactAgents are the agents of project ("" all), hand-off history
// folded, in the board's sort.
func compactAgents(a *nui.App, w *client.Workspace, project string) []client.Agent {
	if w == nil {
		return nil
	}
	proj := map[string]string{}
	for _, t := range w.Tasks {
		proj[t.ID] = t.ProjectID
	}
	var in []client.Agent
	for _, ag := range w.Agents {
		if project == "" || proj[ag.TaskID] == project {
			in = append(in, ag)
		}
	}
	current, _ := graph.Folded(in)
	return graph.SortAgents(current, graph.CurrentPrefs(a).Sort, nui.ApprovalsOf(w))
}

// CompactTimeline is the last hours of the teams at work, no controls.
func CompactTimeline(c *ui.Context, p *nui.Page, w *client.Workspace, project string, hours int) {
	if w == nil {
		nui.Loading(c)
		return
	}
	agents := compactAgents(p.App, w, project)
	if len(agents) == 0 {
		nui.Faint(c, nui.T("No agents yet."))
		return
	}
	box := ui.Column(c).Grow(1).MinHeight(0).MinWidth(0)
	ts := ui.Local(box, "tl-compact", func() timelineState { return timelineState{} })
	box.Children(func() { timelineView(c, p, w, agents, ts, tlOpts{compact: true, hours: hours}) })
}
