package conversations

import (
	"maps"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// state is what the page keeps while the app runs.
type state struct {
	q        *ui.Signal[string] // the search box
	f        *ui.Signal[filters]
	imported *ui.Signal[[]string]        // what the last import brought in
	folded   *ui.Signal[map[string]bool] // the projects and conversations folded, by id
}

func stateOf(a *nui.App) *state {
	return nui.StateOf(a, "pages.conversations", func() *state {
		return &state{ui.NewSignal(""), ui.NewSignal(filters{}), ui.NewSignalFunc([]string(nil), nil), ui.NewSignalFunc(map[string]bool{}, nil)}
	})
}

// fold folds what is under a project or a conversation away, or shows them again.
func (st *state) fold(id string) {
	m := maps.Clone(st.folded.Peek())
	m[id] = !m[id]
	st.folded.Set(m)
}

// edit changes the filters.
func (st *state) edit(fn func(f *filters)) {
	f := st.f.Peek()
	fn(&f)
	st.f.Set(f)
}

// clear drops what narrows the list, whichever of archived shows.
func (st *state) clear() { st.edit(func(f *filters) { *f = filters{arch: f.arch} }) }
