package deliverview

import (
	"maps"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// state is what the viewer keeps while the app runs, whichever page shows
// it (Deliverables, a conversation's side).
type state struct {
	annotations map[string]*annotationDraft
	// opening is an open's progress, by deliverable.
	opening *ui.Signal[map[string]string]
	// version is the version chosen to view, by deliverable (none: the
	// latest).
	version *ui.Signal[map[string]int]
	// viewer is the Deliverables page's image viewer; ovViewer the
	// Overview widget's (imageset.go).
	viewer, ovViewer *kit.Viewer
}

func pageStateOf(a *nui.App) *state {
	return nui.StateOf(a, "deliverview", func() *state {
		return &state{
			annotations: map[string]*annotationDraft{},
			opening:     ui.NewSignalFunc(map[string]string{}, nil),
			version:     ui.NewSignalFunc(map[string]int{}, nil),
			viewer:      kit.NewViewer(),
			ovViewer:    kit.NewViewer(),
		}
	})
}

// put sets, or with the zero value drops, an entry of a map in a signal.
func put[K, V comparable](m *ui.Signal[map[K]V], k K, v V) {
	next := maps.Clone(m.Peek())
	var none V
	if v == none {
		delete(next, k)
	} else {
		next[k] = v
	}
	m.Set(next)
}

// ImageViewer is the Deliverables page's image viewer.
func ImageViewer(a *nui.App) *kit.Viewer { return pageStateOf(a).viewer }

// OverviewViewer is the Overview widget's image viewer.
func OverviewViewer(a *nui.App) *kit.Viewer { return pageStateOf(a).ovViewer }
