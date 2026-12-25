package conversations

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// state is what the page keeps while the app runs.
type state struct {
	q        *ui.Signal[string] // the search box
	f        *ui.Signal[filters]
	imported *ui.Signal[[]string] // what the last import brought in
}

func stateOf(a *nui.App) *state {
	return nui.StateOf(a, "pages.conversations", func() *state {
		return &state{ui.NewSignal(""), ui.NewSignal(filters{}), ui.NewSignalFunc([]string(nil), nil)}
	})
}

// edit changes the filters.
func (st *state) edit(fn func(f *filters)) {
	f := st.f.Peek()
	fn(&f)
	st.f.Set(f)
}

// clear drops what narrows the list, whichever of archived shows.
func (st *state) clear() { st.edit(func(f *filters) { *f = filters{arch: f.arch} }) }
