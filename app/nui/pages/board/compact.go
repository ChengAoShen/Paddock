package board

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/graph"
)

// The board's compact timeline, for the overview's widget: the same code
// as the board's own view, with no toolbar, sized to the box it is put
// in. It keeps no state of the board's (range, zoom) and takes no keys or
// wheel of its own: the overview scrolls the page.

// CompactTimeline is the last hours of the teams at work, no controls.
func CompactTimeline(p *nui.Page, hours int) {
	agents := ui.NewMemoFunc(func() []client.Agent {
		w := p.Workspace()
		if w == nil {
			return nil
		}
		current, _ := graph.Folded(w.Agents)
		return graph.SortBoard(p.App, w, current)
	}, nil)
	ui.Show(func() bool { return p.Workspace() == nil }, func() { nui.Loading() }, func() {
		ui.Show(func() bool { return len(agents.Get()) == 0 }, func() { nui.Faint(nui.T("No agents yet.")) }, func() {
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0)).Children(func() {
				timelineView(p, agents.Get, newTimelineState(), tlOpts{compact: true, hours: hours})
			})
		})
	})
}
