package nui

// Form keeps a form between the person and the source that saves it. The
// Workspace is read again many times while a form is open, and a read may
// be older than what the person just did; a save takes a while to come
// back. Every form that saves as it is edited goes through this one rule,
// so that no field is ever written back under a hand:
//
//   - the save waits until the edit rests: each change starts the wait
//     again, and it does not run down while an input method composes;
//   - one save runs at a time, and what was saved becomes the base only
//     when the source answers (not before);
//   - the source's value replaces the local one only when nothing waits
//     to be saved, no save runs, and no field of the form has the
//     keyboard; a value the form itself replaced a moment ago is an old
//     read, and is passed over.
//
// A form is made once, in the component showing it, and its fields edit it:
//
//	f := nui.NewForm(nui.FormOpts[client.Draft]{
//		Remote: func() client.Draft { return draftOf(p.Workspace(), id) },
//		Save:   nui.SaveForm(p.App, put),
//	})
//	f.Watch(nui.TextBox(f.Text(func(d *client.Draft) *string { return &d.Name }), ""))
//	nui.Toggle(func() bool { return f.Get().ReadOnly }, func(on bool) {
//		f.Edit(func(d *client.Draft) { d.ReadOnly = on })
//	})

import (
	"context"
	"maps"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// FormDelay is how long an edit rests before it is saved.
const FormDelay = 700 * time.Millisecond

// formStaleFor is how long the values a form replaced are taken for old
// reads of the source.
const formStaleFor = 5 * time.Second

// FormOpts set a form up.
type FormOpts[T comparable] struct {
	// Remote is the source's value, followed.
	Remote func() T
	// Save saves v, and calls done when the source answered, on the main
	// thread.
	Save func(v T, done func(error))
	// Same compares what the person sets of two values; nil is ==.
	Same func(a, b T) bool
	// Delay is the rest before a save; 0 is FormDelay.
	Delay time.Duration
}

// Form is a form's value as the person has it, saved as it is edited.
type Form[T comparable] struct {
	o      FormOpts[T]
	c      *ui.Context
	local  *ui.Signal[T]
	saving *ui.Signal[bool]

	base      T // as the source last confirmed it
	remote    T // as the source last said it
	version   uint64
	sent      uint64 // the version of the save that runs
	failed    bool   // the last save failed: the next edit tries again
	focused   int    // fields with the keyboard
	composing bool   // an input method composes in one
	old       []T    // what the form replaced lately
	oldUntil  time.Time
	stop      func() // the wait going on
	gone      bool
}

// NewForm makes the form of the component showing it. An edit still
// waiting as the component goes is saved then.
func NewForm[T comparable](o FormOpts[T]) *Form[T] {
	if o.Same == nil {
		o.Same = func(a, b T) bool { return a == b }
	}
	if o.Delay <= 0 {
		o.Delay = FormDelay
	}
	v := ui.Untrack(o.Remote)
	f := &Form[T]{o: o, c: ui.Current(), local: ui.NewSignal(v), saving: ui.NewSignal(false), base: v, remote: v}
	ui.Watch(o.Remote, func(v, _ T) { f.remote = v; f.take() })
	ui.OnCleanup(func() { f.Flush(); f.gone = true })
	return f
}

// Get is the form's value, followed in a binding.
func (f *Form[T]) Get() T { return f.local.Get() }

// Edit changes the value as the person asked, and saves it once it rests.
func (f *Form[T]) Edit(fn func(v *T)) {
	v := f.local.Peek()
	fn(&v)
	if v == f.local.Peek() {
		return
	}
	f.local.Set(v)
	f.version++
	f.failed = false
	f.wait()
}

// Text is a text field's signal over the string of the value that part
// returns: what is typed edits the form, and what the form takes from the
// source shows.
func (f *Form[T]) Text(part func(v *T) *string) *ui.Signal[string] {
	get := func() string { v := f.local.Get(); return *part(&v) }
	sig := ui.NewSignal(ui.Untrack(get))
	ui.Watch(get, func(v, _ string) { sig.Set(v) })
	ui.Watch(sig.Get, func(v, _ string) { f.Edit(func(t *T) { *part(t) = v }) })
	return sig
}

// field is a text field: what TextBox and TextAreaBox return.
type field interface {
	Composing() bool
	OnFocus(func(bool)) ui.Element
}

// Watch tells the form of one of its text fields: while it has the
// keyboard the source's value stays out, and while an input method
// composes in it the save waits.
func (f *Form[T]) Watch(e field) {
	e.OnFocus(f.Hold)
	ui.Watch(e.Composing, func(on, was bool) {
		if on != was {
			f.compose(on)
		}
	})
}

// Hold is Watch for a field that is not a text element: it has the
// keyboard, or let go of it.
func (f *Form[T]) Hold(focused bool) {
	if focused {
		f.focused++
		return
	}
	f.focused = max(0, f.focused-1)
	f.take()
}

func (f *Form[T]) compose(on bool) {
	f.composing = on
	f.wait()
}

// Dirty says whether an edit waits to be saved.
func (f *Form[T]) Dirty() bool { return !f.o.Same(f.local.Get(), f.base) }

// Saving says, followed, whether a save runs.
func (f *Form[T]) Saving() bool { return f.saving.Get() }

// take shows the source's value, where nothing of the person's stands in
// its way.
func (f *Form[T]) take() {
	if f.Dirty() || f.saving.Peek() || f.focused > 0 || f.composing || f.o.Same(f.remote, f.base) {
		return
	}
	if left := f.oldUntil.Sub(f.c.Now()); left > 0 {
		for _, o := range f.old {
			if f.o.Same(f.remote, o) {
				f.c.After(left, f.take) // a read from before the save, unless it stays
				return
			}
		}
	}
	f.base, f.failed = f.remote, false
	f.local.Set(f.remote)
}

// wait starts the rest before a save again.
func (f *Form[T]) wait() {
	if f.stop != nil {
		f.stop()
		f.stop = nil
	}
	if !f.Dirty() || f.composing || f.failed || f.saving.Peek() || f.gone {
		return
	}
	f.stop = f.c.After(f.o.Delay, f.send)
}

// Flush saves a waiting edit now, without the rest: the form is left, or
// what it edits is about to be used.
func (f *Form[T]) Flush() {
	if f.Dirty() {
		f.send()
	}
}

func (f *Form[T]) send() {
	if f.stop != nil {
		f.stop()
		f.stop = nil
	}
	v := f.local.Peek()
	f.version++ // a save of its own, whatever ran before
	ver := f.version
	f.sent, f.failed = ver, false
	f.saving.Set(true)
	f.o.Save(v, func(err error) {
		if f.sent != ver {
			return // a later save, by now
		}
		f.saving.Set(false)
		if err != nil {
			f.failed = f.o.Same(f.local.Peek(), v)
		} else {
			f.old = append(f.old, f.base)
			if len(f.old) > 4 {
				f.old = f.old[len(f.old)-4:]
			}
			f.oldUntil = f.c.Now().Add(formStaleFor)
			f.base = v
		}
		f.wait() // typed on while it ran
		f.take()
	})
}

// SaveForm is a Form's Save through the App: put runs off the main
// thread, an error shows as a toast, and the workspace is read again
// before the form hears of it.
func SaveForm[T comparable](a *App, put func(ctx context.Context, s client.Source, v T) error) func(v T, done func(error)) {
	return func(v T, done func(error)) {
		a.DoErr(func(ctx context.Context, s client.Source) error { return put(ctx, s, v) }, done)
	}
}

// A control that saves the moment it is changed (a switch, a choice) has
// no form to keep its value: until the save comes back the source still
// says the old value, so the control would spring back under the hand.
// Chosen and Choose are Form's rule for one such control: what was chosen
// shows while its save runs, and for a moment after while reads from
// before the save still come in; a failed save, or any other value from
// the source, gives the control back to the source.
//
//	nui.Toggle(func() bool { return nui.Chosen(a, key, remote()) }, func(on bool) {
//		done := nui.Choose(a, key, remote(), on)
//		a.DoErr(func(ctx context.Context, s client.Source) error { return put(ctx, s, on) }, done)
//	})

// choiceMaxFlight is how long a choice whose save never answers is kept.
const choiceMaxFlight = 75 * time.Second

type choice struct {
	v, was   any
	inFlight int
	caught   bool // the source said v since the save
}

// Chosen is the value a control of key shows: remote, the source's, or
// what the person chose a moment ago (Choose) while the source catches up.
// Followed in a binding.
func Chosen[T comparable](a *App, key string, remote T) T {
	ch := a.choices.Get()[key]
	if ch == nil {
		return remote
	}
	v, ok := ch.v.(T)
	was, _ := ch.was.(T)
	switch {
	case !ok:
		return remote
	case ch.inFlight > 0:
		return v
	case remote == v:
		ch.caught = true
	case remote == was && !ch.caught:
		return v
	}
	return remote
}

// Choose notes that the person set the control of key to v, the source
// saying was, and that a save of it starts. The save calls the function
// returned when the source answered, on the main thread.
func Choose[T comparable](a *App, key string, was, v T) func(error) {
	ch := &choice{was: was, v: v, inFlight: 1}
	if old := a.choices.Peek()[key]; old != nil {
		ch.was, ch.inFlight = old.was, old.inFlight+1
	}
	put := func(c *choice) {
		m := maps.Clone(a.choices.Peek())
		if c == nil {
			delete(m, key)
		} else {
			m[key] = c
		}
		a.choices.Set(m)
	}
	put(ch)
	end := func(c *choice, after time.Duration) {
		time.AfterFunc(after, func() {
			a.Update(func() {
				if a.choices.Peek()[key] == c {
					put(nil)
				}
			})
		})
	}
	end(ch, choiceMaxFlight)
	return func(err error) {
		cur := a.choices.Peek()[key]
		if cur == nil {
			return
		}
		if err != nil {
			put(nil)
			return
		}
		next := *cur
		next.inFlight--
		put(&next)
		if next.inFlight <= 0 {
			end(&next, formStaleFor)
		}
	}
}
