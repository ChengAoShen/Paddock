package nui

// FormSync keeps a form between the person and the source that saves it.
// The Workspace is read again many times while a form is open, and a
// read may be older than what the person just did; a save takes a while
// to come back. Every form that saves as it is edited goes through this
// one rule, so that no field is ever written back under a hand:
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
// A frame calls Begin with the source's value, builds its fields on
// Local (Watch on each text field), and calls End:
//
//	f := e.sync.Begin(d.ID, *d, now)
//	f.Watch(nui.TextBox(c, &f.Local.Name, ""))
//	nui.Toggle(c, &f.Local.ReadOnly)
//	f.End(c, now, save)

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// FormSyncDelay is how long an edit rests before it is saved.
const FormSyncDelay = 700 * time.Millisecond

// formStaleFor is how long the values a form replaced are taken for old
// reads of the source.
const formStaleFor = 5 * time.Second

// FormSync is a form's value as the person has it (Local) and as the
// source last confirmed it (Base).
type FormSync[T comparable] struct {
	Local, Base T
	// Same compares what the person sets of two values; nil is ==.
	Same func(a, b T) bool
	// Delay is the rest before a save; 0 is FormSyncDelay.
	Delay time.Duration

	key       string
	open      bool
	seen      T         // Local at the last End, to see an edit
	edited    time.Time // the last edit, or the last composing frame
	version   uint64    // counts edits
	sent      uint64    // the version of the save that runs
	inFlight  bool
	failed    bool // the last save failed: the next edit tries again
	focused   bool // a watched field has the keyboard, this frame
	composing bool // an input method composes in one, this frame
	held      bool // focused or composing in the last whole frame
	old       []T  // what the form replaced lately
	oldUntil  time.Time
	now       time.Time
}

func (f *FormSync[T]) same(a, b T) bool {
	if f.Same != nil {
		return f.Same(a, b)
	}
	return a == b
}

// Begin starts a frame of the form of key with the source's value. It is
// the only place the source's value comes in.
func (f *FormSync[T]) Begin(key string, remote T, now time.Time) *FormSync[T] {
	f.now = now
	if !f.open || f.key != key {
		*f = FormSync[T]{Local: remote, Base: remote, Same: f.Same, Delay: f.Delay, key: key, open: true, seen: remote, now: now}
		return f
	}
	f.held = f.focused || f.composing
	f.focused, f.composing = false, false
	if f.Dirty() || f.inFlight || f.held || f.same(remote, f.Base) {
		return f
	}
	if now.Before(f.oldUntil) {
		for _, o := range f.old {
			if f.same(remote, o) {
				return f // a read from before the save
			}
		}
	}
	f.Local, f.Base, f.seen, f.failed = remote, remote, remote, false
	return f
}

// Watch tells the form of one of its fields: while it has the keyboard
// the source's value stays out, and while an input method composes in it
// the save waits. It returns e.
func (f *FormSync[T]) Watch(e ui.Element) ui.Element {
	if e.Focused() {
		f.focused = true
	}
	if e.Composing() {
		f.composing = true
	}
	return e
}

// Hold is Watch for a field that is not an element: it has the keyboard,
// or an input method composes in it.
func (f *FormSync[T]) Hold(focused, composing bool) {
	f.focused = f.focused || focused
	f.composing = f.composing || composing
}

// Dirty says whether an edit waits to be saved.
func (f *FormSync[T]) Dirty() bool { return f.open && !f.same(f.Local, f.Base) }

// Saving says whether a save runs.
func (f *FormSync[T]) Saving() bool { return f.inFlight }

// Key is the form's key ("" when none is open).
func (f *FormSync[T]) Key() string {
	if !f.open {
		return ""
	}
	return f.key
}

// Reset closes the form: the next Begin takes the source's value.
func (f *FormSync[T]) Reset() {
	*f = FormSync[T]{Same: f.Same, Delay: f.Delay}
}

func (f *FormSync[T]) delay() time.Duration {
	if f.Delay > 0 {
		return f.Delay
	}
	return FormSyncDelay
}

// note sees an edit since the last frame: it starts the wait again.
func (f *FormSync[T]) note(now time.Time) {
	if f.Local != f.seen {
		f.seen, f.edited, f.failed = f.Local, now, false
		f.version++
	}
	if f.composing {
		f.edited = now
	}
}

// End ends a frame of the form: save is called with the value to save
// once the edit rested, and calls done when the source answered (on the
// main thread). c is asked for the frame the wait ends at; nil in tests
// that step it themselves.
func (f *FormSync[T]) End(c *ui.Context, now time.Time, save func(v T, done func(error))) {
	if !f.open {
		return
	}
	f.now = now
	f.note(now)
	if !f.Dirty() || f.inFlight || f.failed {
		return
	}
	left := f.delay() - now.Sub(f.edited)
	if f.composing {
		left = f.delay()
	}
	if left > 0 {
		if c != nil {
			c.After(left)
		}
		return
	}
	f.send(save)
}

// Flush saves a waiting edit now, without the rest: the form is left, or
// what it edits is about to be used.
func (f *FormSync[T]) Flush(save func(v T, done func(error))) {
	if !f.open {
		return
	}
	f.note(f.now)
	if f.Dirty() {
		f.send(save)
	}
}

func (f *FormSync[T]) send(save func(v T, done func(error))) {
	v, key := f.Local, f.key
	f.version++ // a save of its own, whatever ran before
	ver := f.version
	f.inFlight, f.sent, f.failed = true, ver, false
	save(v, func(err error) {
		if !f.open || f.key != key || f.sent != ver {
			return // another form, or a later save, by now
		}
		f.inFlight = false
		if err != nil {
			f.failed = true
			return
		}
		f.old = append(f.old, f.Base)
		if len(f.old) > 4 {
			f.old = f.old[len(f.old)-4:]
		}
		f.oldUntil = f.now.Add(formStaleFor)
		f.Base = v
	})
}

// SaveForm is a FormSync's save through the App: put runs off the main
// thread, an error shows as a toast, and the workspace is read again
// before the form hears of it.
func SaveForm[T comparable](a *App, put func(ctx context.Context, s client.Source, v T) error) func(v T, done func(error)) {
	return func(v T, done func(error)) {
		a.DoErr(func(ctx context.Context, s client.Source) error { return put(ctx, s, v) }, done)
	}
}

// A control that saves the moment it is changed (a switch, a choice) has
// no form to keep its value: the next frame reads the source again, and
// until the save comes back the source still says the old value, so the
// control would spring back under the hand. Chosen and Choose are
// FormSync's rule for one such control: what was chosen shows while its
// save runs, and for a moment after while reads from before the save
// still come in; a failed save, or any other value from the source,
// gives the control back to the source.

// choiceMaxFlight is how long a choice whose save never answers is kept.
const choiceMaxFlight = 75 * time.Second

type choice struct {
	v, was   any
	inFlight int
	until    time.Time
}

// Chosen is the value a control of key shows: remote, the source's, or
// what the person chose a moment ago (Choose) while the source catches up.
func Chosen[T comparable](a *App, key string, remote T) T {
	ch := a.choices[key]
	if ch == nil {
		return remote
	}
	v, ok := ch.v.(T)
	was, _ := ch.was.(T)
	now := time.Now()
	switch {
	case !ok || now.After(ch.until):
	case remote == v:
		if ch.inFlight > 0 {
			return v
		}
	case ch.inFlight > 0, remote == was:
		return v
	}
	delete(a.choices, key)
	return remote
}

// Choose notes that the person set the control of key to v, the source
// saying was, and that a save of it starts. The save calls the function
// returned when the source answered, on the main thread.
func Choose[T comparable](a *App, key string, was, v T) func(error) {
	if a.choices == nil {
		a.choices = map[string]*choice{}
	}
	ch := a.choices[key]
	if ch == nil {
		ch = &choice{was: was}
		a.choices[key] = ch
	}
	ch.v = v
	ch.inFlight++
	ch.until = time.Now().Add(choiceMaxFlight)
	return func(err error) {
		if a.choices[key] != ch {
			return
		}
		ch.inFlight--
		switch {
		case err != nil:
			delete(a.choices, key)
		case ch.inFlight == 0:
			ch.until = time.Now().Add(formStaleFor)
		}
	}
}
