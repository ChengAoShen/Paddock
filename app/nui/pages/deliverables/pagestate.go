package deliverables

import (
	"github.com/egoist/mygo/ui/editor"

	"paddock/app/nui"
	"paddock/app/nui/kit"
)

type pageState struct {
	sharing     *shareDialogState
	annotations map[string]*annotationDraft
	typeF       string
	projectF    string
	convF       string
	query       string
	sortBy      string
	others      bool
	fromConv    string
	taskF       string // ?task=: one task's deliverables (the board's count); "" all
	opening     map[string]string
	renaming    renameState
	codes       map[string]*editor.State
	diffs       map[string][]*editor.DiffState
	// viewer is the image viewer of this page; ovViewer the Overview
	// widget's (imageset.go).
	viewer   kit.Viewer
	ovViewer kit.Viewer
}

func pageStateOf(a *nui.App) *pageState {
	return nui.StateOf[pageState](a, "pages.deliverables", func() *pageState {
		return &pageState{
			annotations: map[string]*annotationDraft{},
			typeF:       "all",
			projectF:    "all",
			convF:       "all",
			sortBy:      "time",
			opening:     map[string]string{},
			codes:       map[string]*editor.State{},
			diffs:       map[string][]*editor.DiffState{},
		}
	})
}
