package nui

import (
	"errors"
	"testing"
	"time"
)

type formVal struct {
	Name string
	On   bool
}

// formSaver is a source that answers when the test says so.
type formSaver struct {
	saved []formVal
	done  []func(error)
}

func (s *formSaver) save(v formVal, done func(error)) {
	s.saved = append(s.saved, v)
	s.done = append(s.done, done)
}

// A switch flipped stays flipped while the Workspace still reads the old
// value: before the save, while it runs, and when an old read arrives
// after it came back.
func TestFormSyncToggleKeepsAgainstOldSnapshot(t *testing.T) {
	var f FormSync[formVal]
	var s formSaver
	old := formVal{Name: "DG"}
	now := time.Unix(1000, 0)
	step := func(remote formVal, d time.Duration) {
		now = now.Add(d)
		f.Begin("d1", remote, now)
		f.End(nil, now, s.save)
	}
	step(old, 0)
	f.Local.On = true // the person flips it
	step(old, 16*time.Millisecond)
	if !f.Local.On || len(s.saved) != 0 {
		t.Fatalf("flipped back or saved at once: %+v %d", f.Local, len(s.saved))
	}
	step(old, FormSyncDelay)
	if len(s.saved) != 1 || !s.saved[0].On || !f.Saving() {
		t.Fatalf("not saved after the rest: %+v", s.saved)
	}
	// The save runs; the Workspace is read again with the old value.
	for i := 0; i < 5; i++ {
		step(old, 16*time.Millisecond)
		if !f.Local.On {
			t.Fatal("the old snapshot flipped the switch back while the save ran")
		}
	}
	if f.Base.On {
		t.Fatal("the base moved before the source answered")
	}
	if len(s.saved) != 1 {
		t.Fatalf("a second save while one runs: %d", len(s.saved))
	}
	s.done[0](nil)
	// An old read still arrives after the answer.
	step(old, 16*time.Millisecond)
	if !f.Local.On {
		t.Fatal("an old snapshot after the save flipped the switch back")
	}
	// The new value, then a change made elsewhere, do come in.
	step(formVal{Name: "DG", On: true}, 16*time.Millisecond)
	step(formVal{Name: "Lead", On: true}, 16*time.Millisecond)
	if f.Local.Name != "Lead" {
		t.Fatalf("a change from the source did not come in: %+v", f.Local)
	}
	if len(s.saved) != 1 {
		t.Fatalf("saved %d times", len(s.saved))
	}
}

// Typing: each key starts the wait again, composing holds it, and the
// source's value never replaces a field that has the keyboard.
func TestFormSyncTypingDebounceAndIME(t *testing.T) {
	var f FormSync[formVal]
	var s formSaver
	old := formVal{}
	now := time.Unix(1000, 0)
	frame := func(d time.Duration, focused, composing bool, edit func()) {
		now = now.Add(d)
		f.Begin("d1", old, now)
		f.Hold(focused, composing)
		if edit != nil {
			edit()
		}
		f.End(nil, now, s.save)
	}
	frame(0, true, false, nil)
	// a key every 400ms: more than the rest in all, never a rest
	for _, r := range "DG" {
		frame(400*time.Millisecond, true, false, func() { f.Local.Name += string(r) })
	}
	frame(400*time.Millisecond, true, false, nil)
	if len(s.saved) != 0 {
		t.Fatalf("saved between keys: %+v", s.saved)
	}
	// choosing a candidate takes two seconds: nothing is saved meanwhile
	for i := 0; i < 20; i++ {
		frame(100*time.Millisecond, true, true, nil)
	}
	if len(s.saved) != 0 {
		t.Fatalf("saved while composing: %+v", s.saved)
	}
	frame(16*time.Millisecond, true, false, func() { f.Local.Name += "负责人" })
	frame(FormSyncDelay-50*time.Millisecond, true, false, nil)
	if len(s.saved) != 0 {
		t.Fatalf("saved before the rest: %+v", s.saved)
	}
	frame(100*time.Millisecond, true, false, nil)
	if len(s.saved) != 1 || s.saved[0].Name != "DG负责人" {
		t.Fatalf("saved %+v", s.saved)
	}
	// typed on while the save runs: kept, and saved after it
	frame(16*time.Millisecond, true, false, func() { f.Local.Name += "A" })
	s.done[0](nil)
	frame(16*time.Millisecond, true, false, nil)
	if f.Local.Name != "DG负责人A" {
		t.Fatalf("the answer of a save replaced what was typed since: %q", f.Local.Name)
	}
	frame(FormSyncDelay, true, false, nil)
	if len(s.saved) != 2 || s.saved[1].Name != "DG负责人A" {
		t.Fatalf("the later edit was not saved: %+v", s.saved)
	}
	s.done[1](nil)
	// saved and at rest, the field still has the keyboard: the source's
	// other value stays out until it is left
	old = formVal{Name: "elsewhere"}
	frame(16*time.Millisecond, true, false, nil)
	frame(16*time.Millisecond, true, false, nil)
	if f.Local.Name != "DG负责人A" {
		t.Fatalf("a focused field was overwritten: %q", f.Local.Name)
	}
	frame(16*time.Millisecond, false, false, nil)
	frame(16*time.Millisecond, false, false, nil)
	if f.Local.Name != "elsewhere" {
		t.Fatalf("left, the source's value did not come in: %q", f.Local.Name)
	}
}

// A failed save keeps the edit and does not try again until the next one;
// another key is another form.
func TestFormSyncFailureAndKey(t *testing.T) {
	var f FormSync[formVal]
	var s formSaver
	now := time.Unix(1000, 0)
	step := func(key string, remote formVal, d time.Duration) {
		now = now.Add(d)
		f.Begin(key, remote, now)
		f.End(nil, now, s.save)
	}
	step("a", formVal{}, 0)
	f.Local.Name = "x"
	step("a", formVal{}, 16*time.Millisecond)
	step("a", formVal{}, FormSyncDelay)
	s.done[0](errors.New("refused"))
	step("a", formVal{}, 2*FormSyncDelay)
	if len(s.saved) != 1 || f.Local.Name != "x" || !f.Dirty() {
		t.Fatalf("after a failure: saved %d, local %+v", len(s.saved), f.Local)
	}
	f.Local.Name = "xy"
	step("a", formVal{}, 16*time.Millisecond)
	step("a", formVal{}, FormSyncDelay)
	if len(s.saved) != 2 {
		t.Fatalf("the next edit did not save: %d", len(s.saved))
	}
	// the form of another key: the late answer of the old one is nothing
	step("b", formVal{Name: "other"}, 16*time.Millisecond)
	s.done[1](nil)
	if f.Local.Name != "other" || f.Base.Name != "other" || f.Saving() {
		t.Fatalf("another form took the old one's answer: %+v %+v", f.Local, f.Base)
	}
	// Flush saves without the rest
	f.Local.On = true
	f.Flush(s.save)
	if len(s.saved) != 3 || !s.saved[2].On {
		t.Fatalf("Flush did not save: %+v", s.saved)
	}
}

// A control that saves at once keeps what was chosen while the save runs
// and against the old value read just after; a failure, the window's end
// or a change made elsewhere give the source's value back.
func TestChosenHoldsWhileSaving(t *testing.T) {
	a := &App{}
	const key = "k"
	if !Chosen(a, key, true) {
		t.Fatal("nothing chosen: the source's value")
	}
	done := Choose(a, key, true, false)
	for range 3 {
		if Chosen(a, key, true) {
			t.Fatal("the old value came back while the save ran")
		}
	}
	if Chosen(a, key, false) {
		t.Fatal("the new value read while saving is not the chosen one")
	}
	done(nil)
	if Chosen(a, key, true) {
		t.Fatal("an old read just after the save flipped it back")
	}
	if Chosen(a, key, false) || a.choices[key] != nil {
		t.Fatal("the source caught up: the choice is over")
	}
	if !Chosen(a, key, true) {
		t.Fatal("a change made elsewhere later did not come in")
	}

	// the window ends: the source's value, whatever it is
	Choose(a, key, true, false)(nil)
	a.choices[key].until = time.Now().Add(-time.Second)
	if !Chosen(a, key, true) || a.choices[key] != nil {
		t.Fatal("the old value is still held after the window")
	}

	// a failure gives the source's value back at once
	Choose(a, key, true, false)(errors.New("refused"))
	if !Chosen(a, key, true) {
		t.Fatal("a refused choice is still shown")
	}

	// two changes in a row: the first answer does not end the second
	first := Choose(a, key, "a", "b")
	second := Choose(a, key, "b", "c")
	first(nil)
	if got := Chosen(a, key, "b"); got != "c" {
		t.Fatalf("the first save's answer showed %q", got)
	}
	second(nil)
	if got := Chosen(a, key, "a"); got != "c" {
		t.Fatalf("the value before both showed %q", got)
	}
	if got := Chosen(a, key, "z"); got != "z" {
		t.Fatalf("a third value from the source did not come in: %q", got)
	}

	// an answer for a choice that is gone is nothing
	late := Choose(a, key, 1, 2)
	delete(a.choices, key)
	late(nil)
	if Chosen(a, key, 1) != 1 {
		t.Fatal("a late answer brought a choice back")
	}
}
