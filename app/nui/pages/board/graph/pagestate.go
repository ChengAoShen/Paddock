package graph

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// graphState is what outlives the Graph's view: the preferences, the
// search, and whether its "＋ New" list is open.
type graphState struct {
	widths map[string]float32
	prefs  *ui.Signal[prefsVal]
	search *ui.Signal[searchVal]
	last   *gview // the graph shown last (Debug, tests)

	newMenu *ui.Signal[bool] // the "＋ New" list open now; nil or false: none
}

// prefsVal are the preferences, and how often they were changed.
type prefsVal struct {
	Prefs
	ver int
}

// searchVal is what is searched, the match shown, and how often it changed.
type searchVal struct {
	q      string
	i, ver int
}

func pageStateOf(a *nui.App) *graphState {
	return nui.StateOf(a, "pages.board.graph", func() *graphState {
		return &graphState{
			widths: map[string]float32{},
			prefs:  ui.NewSignalFunc(prefsVal{Prefs: loadPrefs(a)}, nil),
			search: ui.NewSignal(searchVal{}),
		}
	})
}
