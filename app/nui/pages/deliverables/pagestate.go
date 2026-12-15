package deliverables

import (
	"paddock/app/nui"
)

// pageState is the page's filters, kept while the app runs.
type pageState struct {
	typeF    string
	projectF string
	convF    string
	query    string
	sortBy   string
	others   bool
	fromConv string
	taskF    string // ?task=: one task's deliverables (the board's count); "" all
}

func pageStateOf(a *nui.App) *pageState {
	return nui.StateOf[pageState](a, "pages.deliverables", func() *pageState {
		return &pageState{typeF: "all", projectF: "all", convF: "all", sortBy: "time"}
	})
}
