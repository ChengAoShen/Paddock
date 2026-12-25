package nui

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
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

// formWindow shows a form over remote with a text field and a switch.
func formWindow(remote *ui.Signal[formVal], s *formSaver) (*Form[formVal], *ui.Tester) {
	var f *Form[formVal]
	tt := ui.NewTester(func() {
		f = NewForm(FormOpts[formVal]{Remote: remote.Get, Save: s.save})
		f.Watch(TextBox(f.Text(func(v *formVal) *string { return &v.Name }), "Name"))
		Toggle(func() bool { return f.Get().On }, func(on bool) { f.Edit(func(v *formVal) { v.On = on }) }).Label("On")
		Btn("Elsewhere", "", BtnDefault, BtnMd).OnClick(func() {})
	}, 400, 300)
	tt.Frame()
	return f, tt
}

func click(t *testing.T, tt *ui.Tester, what string) {
	t.Helper()
	if err := tt.Click(what); err != nil {
		t.Fatal(err)
	}
}

// A switch flipped stays flipped while the Workspace still reads the old
// value: before the save, while it runs, and when an old read arrives
// after it came back.
func TestFormToggleKeepsAgainstOldSnapshot(t *testing.T) {
	remote, s := ui.NewSignal(formVal{Name: "DG"}), &formSaver{}
	f, tt := formWindow(remote, s)
	click(t, tt, "On")
	if !f.Get().On || len(s.saved) != 0 {
		t.Fatalf("flipped back or saved at once: %+v %d", f.Get(), len(s.saved))
	}
	tt.Advance(FormDelay)
	if len(s.saved) != 1 || !s.saved[0].On || !f.Saving() {
		t.Fatalf("not saved after the rest: %+v", s.saved)
	}
	// The save runs; the Workspace is read again with the old value, and an
	// old read still arrives after the answer.
	reread := func() {
		remote.Set(formVal{Name: "DG", On: true})
		remote.Set(formVal{Name: "DG"})
		tt.Frame()
	}
	reread()
	if !f.Get().On || f.base.On || len(s.saved) != 1 {
		t.Fatalf("while the save ran: %+v, base %+v, %d saves", f.Get(), f.base, len(s.saved))
	}
	s.done[0](nil)
	reread()
	if !f.Get().On {
		t.Fatal("an old snapshot after the save flipped the switch back")
	}
	// The new value, then a change made elsewhere, do come in.
	remote.Set(formVal{Name: "DG", On: true})
	tt.Frame()
	remote.Set(formVal{Name: "Lead", On: true})
	tt.Frame()
	if f.Get().Name != "Lead" || !tt.HasText("Lead") || len(s.saved) != 1 {
		t.Fatalf("a change from the source did not come in: %+v, %d saves", f.Get(), len(s.saved))
	}
}

// Typing: each key starts the wait again, composing holds it, and the
// source's value never replaces a field that has the keyboard.
func TestFormTypingDebounceAndIME(t *testing.T) {
	remote, s := ui.NewSignal(formVal{}), &formSaver{}
	f, tt := formWindow(remote, s)
	click(t, tt, "Name")
	for _, r := range "DG" { // more than the rest in all, never a rest
		tt.Type(string(r))
		tt.Advance(400 * time.Millisecond)
	}
	if len(s.saved) != 0 {
		t.Fatalf("saved between keys: %+v", s.saved)
	}
	tt.Compose("fuzeren", 7)
	tt.Advance(2 * time.Second) // choosing a candidate
	if len(s.saved) != 0 {
		t.Fatalf("saved while composing: %+v", s.saved)
	}
	tt.Type("负责人")
	tt.Advance(FormDelay - 100*time.Millisecond)
	if len(s.saved) != 0 {
		t.Fatalf("saved before the rest: %+v", s.saved)
	}
	tt.Advance(100 * time.Millisecond)
	if len(s.saved) != 1 || s.saved[0].Name != "DG负责人" {
		t.Fatalf("saved %+v", s.saved)
	}
	// typed on while the save runs: kept, and saved after it
	tt.Type("A")
	s.done[0](nil)
	tt.Frame()
	if f.Get().Name != "DG负责人A" {
		t.Fatalf("the answer of a save replaced what was typed since: %q", f.Get().Name)
	}
	tt.Advance(FormDelay)
	if len(s.saved) != 2 || s.saved[1].Name != "DG负责人A" {
		t.Fatalf("the later edit was not saved: %+v", s.saved)
	}
	s.done[1](nil)
	// saved and at rest, the field still has the keyboard: the source's
	// other value stays out until it is left
	remote.Set(formVal{Name: "elsewhere"})
	tt.Frame()
	if f.Get().Name != "DG负责人A" {
		t.Fatalf("a focused field was overwritten: %q", f.Get().Name)
	}
	click(t, tt, "Elsewhere")
	tt.Key(0, ui.KeyTab)
	if f.Get().Name != "elsewhere" {
		t.Fatalf("left, the source's value did not come in: %q", f.Get().Name)
	}
}

// A failed save keeps the edit and does not try again until the next one;
// a form that goes saves what waits, and hears nothing of a late answer.
func TestFormFailureAndLeaving(t *testing.T) {
	remote, s := ui.NewSignal(formVal{}), &formSaver{}
	f, tt := formWindow(remote, s)
	click(t, tt, "On")
	tt.Advance(FormDelay)
	s.done[0](errors.New("refused"))
	tt.Advance(3 * FormDelay)
	if len(s.saved) != 1 || !f.Get().On || !f.Dirty() {
		t.Fatalf("after a failure: saved %d, local %+v", len(s.saved), f.Get())
	}
	click(t, tt, "Name")
	tt.Type("x")
	tt.Advance(FormDelay)
	if len(s.saved) != 2 {
		t.Fatalf("the next edit did not save: %d", len(s.saved))
	}
	s.done[1](nil)
	tt.Type("y")
	tt.Close() // left with an edit waiting
	if len(s.saved) != 3 || s.saved[2].Name != "xy" {
		t.Fatalf("leaving did not save: %+v", s.saved)
	}
}

// A control that saves at once keeps what was chosen while the save runs
// and against the old value read just after; a failure or a change made
// elsewhere give the source's value back.
func TestChosenHoldsWhileSaving(t *testing.T) {
	b := NewSourceBackend(sample.New(false), Platform{})
	a := New(b, Options{Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	const key = "k"
	if !Chosen(a, key, true) {
		t.Fatal("nothing chosen: the source's value")
	}
	done := Choose(a, key, true, false)
	if Chosen(a, key, true) || Chosen(a, key, false) {
		t.Fatal("the chosen value does not hold while its save runs")
	}
	done(nil)
	if Chosen(a, key, true) {
		t.Fatal("an old read just after the save flipped it back")
	}
	if Chosen(a, key, false) {
		t.Fatal("the source caught up")
	}
	if !Chosen(a, key, true) {
		t.Fatal("a change made elsewhere later did not come in")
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
	late := Choose(a, "other", 1, 2)
	a.choices.Set(map[string]*choice{})
	late(nil)
	if Chosen(a, "other", 1) != 1 {
		t.Fatal("a late answer brought a choice back")
	}
}
