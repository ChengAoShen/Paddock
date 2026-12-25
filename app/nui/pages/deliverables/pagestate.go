package deliverables

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// state is the page's filters and where its list is scrolled to, kept
// while the app runs.
type state struct {
	typeF, projectF, convF, sortBy, query *ui.Signal[string]
	others                                *ui.Signal[bool]
	taskF                                 *ui.Signal[string] // ?task=: one task's deliverables (the board's count); "" all
	scroll                                *ui.ScrollState
}

func stateOf(a *nui.App) *state {
	return nui.StateOf(a, "pages.deliverables", func() *state {
		return &state{typeF: ui.NewSignal("all"), projectF: ui.NewSignal("all"), convF: ui.NewSignal("all"), sortBy: ui.NewSignal("time"),
			query: ui.NewSignal(""), others: ui.NewSignal(false), taskF: ui.NewSignal(""), scroll: ui.NewScrollState()}
	})
}

// opened takes the filter the page was opened with (?session=, ?task=).
func (p *page) opened() {
	ui.Watch(func() string { return p.Query("session") }, func(id, _ string) {
		if id != "" {
			p.convF.Set(id)
		}
	})
	ui.Watch(func() string { return p.Query("task") }, func(id, _ string) {
		p.taskF.Set(id)
		if id != "" {
			// Opened from a board card's count: that task's, every other
			// filter cleared, so the page shows as many as the card counted.
			for _, f := range []*ui.Signal[string]{p.typeF, p.projectF, p.convF} {
				f.Set("all")
			}
			p.query.Set("")
			p.others.Set(false)
		}
	})
}

// setConv shows one conversation's, or all's; the path no longer says
// another.
func (p *page) setConv(id string) {
	p.convF.Set(id)
	if p.Query("session") != "" {
		p.Replace("/deliverables")
	}
}
