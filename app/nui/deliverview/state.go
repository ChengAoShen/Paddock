package deliverview

import (
	"github.com/egoist/mygo/ui/editor"

	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// state is what the viewer, its menu and its dialogs keep while the app
// runs, whichever page shows them (Deliverables, a conversation's side).
type state struct {
	sharing     *publishDialogState
	annotations map[string]*annotationDraft
	opening     map[string]string
	// version is the version chosen to view, by deliverable (none: the
	// latest).
	version  map[string]int
	renaming renameState
	codes    map[string]*editor.State
	diffs    map[string][]*editor.DiffState
	// viewer is the Deliverables page's image viewer; ovViewer the
	// Overview widget's (imageset.go).
	viewer   kit.Viewer
	ovViewer kit.Viewer
}

func pageStateOf(a *nui.App) *state {
	return nui.StateOf[state](a, "deliverview", func() *state {
		return &state{
			annotations: map[string]*annotationDraft{},
			opening:     map[string]string{},
			version:     map[string]int{},
			codes:       map[string]*editor.State{},
			diffs:       map[string][]*editor.DiffState{},
		}
	})
}

// ImageViewer is the Deliverables page's image viewer.
func ImageViewer(a *nui.App) *kit.Viewer { return &pageStateOf(a).viewer }

// OverviewViewer is the Overview widget's image viewer.
func OverviewViewer(a *nui.App) *kit.Viewer { return &pageStateOf(a).ovViewer }
