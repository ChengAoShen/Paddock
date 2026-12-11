package graph

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The draft's editor is never written back under a hand: while a field is
// typed in, an input method composes, or a switch was just flipped, a
// Workspace that still has the old draft leaves the editor as it is, and
// what was edited is saved once it rests.
func TestGraphDraftEditorKeepsEditsOverOldSnapshot(t *testing.T) {
	_, m, tt, s0 := newAdvisorApp(t)
	tt.Key(0, ui.KeyN)
	frames(tt, 3, 16*time.Millisecond)
	if err := tt.Click("New empty folder…"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3, 16*time.Millisecond)
	tt.Type("~/Projects/fresh")
	frames(tt, 2, 16*time.Millisecond)
	if err := tt.Click("Create"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 6, 16*time.Millisecond)
	ds := drafts(t, m)
	if len(ds) != 1 || s0.selected != ds[0].ID {
		t.Fatalf("drafts %+v, selected %q", ds, s0.selected)
	}
	old := ds[0]
	// oldSnapshot has the Workspace read again with the draft as it was
	// before the edit: another window touched it, or a slow read came in.
	pushes := 0
	oldSnapshot := func() {
		t.Helper()
		pushes++
		d := old
		d.Task = strings.Repeat("old ", pushes)
		if _, err := m.PutDraft(t.Context(), d); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 12; i++ {
			frames(tt, 1, 16*time.Millisecond)
			time.Sleep(2 * time.Millisecond)
		}
	}

	// Typing: the old snapshot comes between two keys.
	if err := tt.Click("What it is there for, in a sentence or two"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 2, 16*time.Millisecond)
	tt.Type("Keeps the ")
	frames(tt, 2, 16*time.Millisecond)
	oldSnapshot()
	if got := s0.ed.Local.Duty; got != "Keeps the " {
		t.Fatalf("the old snapshot wrote over the typing: %q", got)
	}
	tt.Type("README true")
	frames(tt, 2, 16*time.Millisecond)
	if got := s0.ed.Local.Duty; got != "Keeps the README true" {
		t.Fatalf("typed %q", got)
	}

	// The wait starts again at each key, and does not run down while an
	// input method composes.
	tt.Advance(draftSave - 100*time.Millisecond)
	frames(tt, 2, 16*time.Millisecond)
	tt.Type("!")
	frames(tt, 2, 16*time.Millisecond)
	tt.Advance(draftSave - 100*time.Millisecond)
	frames(tt, 3, 16*time.Millisecond)
	if d := drafts(t, m)[0]; d.Duty != "" {
		t.Fatalf("saved before the edit rested: %q", d.Duty)
	}
	tt.Compose("wen", 3)
	frames(tt, 2, 16*time.Millisecond)
	for i := 0; i < 4; i++ {
		tt.Advance(draftSave)
		frames(tt, 2, 16*time.Millisecond)
	}
	if d := drafts(t, m)[0]; d.Duty != "" {
		t.Fatalf("saved in the middle of a composition: %q", d.Duty)
	}
	oldSnapshot()
	if got := s0.ed.Local.Duty; got != "Keeps the README true!" {
		t.Fatalf("the old snapshot wrote over the composing field: %q", got)
	}
	tt.Compose("", 0)
	tt.Type("文")
	frames(tt, 2, 16*time.Millisecond)
	tt.Advance(draftSave + 50*time.Millisecond)
	frames(tt, 3, 16*time.Millisecond)
	settle(tt, func() bool { return !s0.ed.Saving() && !s0.ed.Dirty() })
	if d := drafts(t, m)[0]; d.Duty != "Keeps the README true!文" {
		t.Fatalf("not saved: %q", d.Duty)
	}

	// A switch: flipped, and the old snapshot comes before the save.
	old = drafts(t, m)[0]
	if old.ReadOnly {
		t.Fatal("the draft starts read only")
	}
	r, ok := tt.Find("Read only") // the label; its switch is at its right
	if !ok {
		t.Fatal("no Read only switch")
	}
	tt.ClickAt(r.X+r.W+8+14, r.Y+r.H/2)
	frames(tt, 2, 16*time.Millisecond)
	if !s0.ed.Local.ReadOnly {
		t.Fatalf("the click did not flip the switch: %q", tt.Texts())
	}
	oldSnapshot()
	if !s0.ed.Local.ReadOnly {
		t.Fatal("the old snapshot flipped the switch back")
	}
	tt.Advance(draftSave + 50*time.Millisecond)
	frames(tt, 3, 16*time.Millisecond)
	settle(tt, func() bool { return !s0.ed.Saving() && !s0.ed.Dirty() })
	if d := drafts(t, m)[0]; !d.ReadOnly || d.Duty != "Keeps the README true!文" {
		t.Fatalf("the switch was not saved: %+v", d)
	}
	frames(tt, 6, 16*time.Millisecond)
	if !s0.ed.Local.ReadOnly {
		t.Fatal("the switch flipped back after its save")
	}

	// With nothing waiting and no field held, the source's value comes in.
	d := drafts(t, m)[0]
	d.Duty = "Set from another window"
	if _, err := m.PutDraft(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	settle(tt, func() bool { return s0.ed.Local.Duty == d.Duty })
	if s0.ed.Local.Duty != d.Duty {
		t.Fatalf("the source's change did not come in: %q", s0.ed.Local.Duty)
	}
}
