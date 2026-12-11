package deliverables

import (
	"github.com/egoist/mygo/ui/editor"
	"paddock/app/nui"
)

type pageState struct {
	typeF    string
	projectF string
	convF    string
	query    string
	sortBy   string
	others   bool
	fromConv string
	opening  map[string]string
	renaming renameState
	codes    map[string]*editor.State
	diffs    map[string][]*editor.DiffState
}

func pageStateOf(a *nui.App) *pageState {
	return nui.StateOf[pageState](a, "pages.deliverables", func() *pageState {
		return &pageState{
			typeF:    "all",
			projectF: "all",
			convF:    "all",
			sortBy:   "time",
			opening:  map[string]string{},
			codes:    map[string]*editor.State{},
			diffs:    map[string][]*editor.DiffState{},
		}
	})
}
