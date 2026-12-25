package plan

import (
	"github.com/egoist/mygo/ui"
)

// draft is a form's values until its drawer saves them.
type draft[T any] struct{ *ui.Signal[T] }

func newDraft[T any](v T) draft[T] { return draft[T]{ui.NewSignalFunc(v, nil)} }

func (d draft[T]) edit(fn func(v *T)) {
	v := d.Peek()
	fn(&v)
	d.Set(v)
}

// text is a text field's signal over the string of the form that part
// returns.
func (d draft[T]) text(part func(v *T) *string) *ui.Signal[string] {
	get := func() string { v := d.Get(); return *part(&v) }
	sig := ui.NewSignal(ui.Untrack(get))
	ui.Watch(get, func(v, _ string) { sig.Set(v) })
	ui.Watch(sig.Get, func(v, _ string) {
		if v != ui.Untrack(get) {
			d.edit(func(t *T) { *part(t) = v })
		}
	})
	return sig
}
