package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// ⌃Tab and ⌃⇧Tab go round the open columns, past the last to the first.
func TestCtrlTabCyclesColumns(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	nui.OpenBeside(a, "a-backend")
	frames(tt, 3)
	nui.OpenBeside(a, "a-review")
	frames(tt, 3)
	wantCols(t, a, "a-review", "a-lead", "a-backend", "a-review")
	tt.Key(ui.Ctrl, ui.KeyTab)
	frames(tt, 3)
	wantCols(t, a, "a-lead", "a-lead", "a-backend", "a-review")
	tt.Key(ui.Ctrl, ui.KeyTab)
	frames(tt, 3)
	wantCols(t, a, "a-backend", "a-lead", "a-backend", "a-review")
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	frames(tt, 3)
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	frames(tt, 3)
	wantCols(t, a, "a-review", "a-lead", "a-backend", "a-review")
}

// With many agents the sidebar's tree is taller than the window: the row
// of the conversation shown is scrolled into view, and again when the
// route changes.
func TestTreeScrollsToCurrent(t *testing.T) {
	t.Setenv("PADDOCK_MOCK_AGENTS", "150")
	a, m := newAppOn(t, idle, "/board", false)
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Two workers far down the tree, of different tasks.
	var picks []client.Agent
	for i := len(w.Agents) - 1; i >= 0 && len(picks) < 2; i-- {
		ag := w.Agents[i]
		if ag.ParentID != "" && ag.Role == client.RoleWorker && (len(picks) == 0 || picks[0].TaskID != ag.TaskID) {
			picks = append(picks, ag)
		}
	}
	if len(picks) < 2 {
		t.Fatal("no workers in the crowd")
	}
	for i := range picks { // several have the same name
		picks[i].Name = "Worker number " + picks[i].ID
		if err := m.Rename(t.Context(), picks[i].ID, picks[i].Name); err != nil {
			t.Fatal(err)
		}
	}
	a.Refresh()
	tt := window(t, a.View, 1440, 900)
	for _, ag := range picks {
		a.Go("/session/" + ag.ID)
		frames(tt, 10)
		r := navRowAt(t, tt, nui.RoleName(ag))
		if r.Y < 0 || r.Y+r.H > 900 {
			t.Fatalf("%s's row is out of view at y=%v", ag.ID, r.Y)
		}
	}
}
