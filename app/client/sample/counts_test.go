package sample

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/internal/agents"
)

// One fixture, one set of numbers (B3): the sidebar's badges sum to the
// items waiting (Counts.Waiting, the tray's badge); the members whose dot
// says waiting are Counts.NeedsYou (the tray's and top bar's waiting);
// the busy members Counts.Busy (their running); and a task's board column
// is its State through agents.PhaseOf, so the board and the Overview's
// column counts read the same thing.
func TestCountsAgree(t *testing.T) {
	w, err := New(false).Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if w.Counts != client.CountsOf(w.Agents) {
		t.Fatalf("Workspace.Counts %+v, CountsOf %+v", w.Counts, client.CountsOf(w.Agents))
	}
	badges, needs, busy := 0, 0, 0
	for _, a := range w.Agents {
		if a.Role == client.RoleHistory {
			continue
		}
		badges += a.Waiting // the sidebar's badge of each row (pendingFor)
		if a.Role != client.RoleLead && a.Role != client.RoleWorker && a.Role != client.RoleReviewer {
			continue
		}
		switch {
		case a.Shown() == client.StatusWaiting:
			needs++
		case client.Busy(a.State), client.Working(a):
			busy++
		}
	}
	c := w.Counts
	if badges != c.Waiting || needs != c.NeedsYou || busy != c.Busy() {
		t.Fatalf("sidebar badges %d needs %d busy %d; counts %+v", badges, needs, busy, c)
	}
	if c.Waiting == 0 || c.NeedsYou == 0 || c.Busy() == 0 {
		t.Fatalf("the sample should have something of each: %+v", c)
	}
	for _, tk := range w.Tasks {
		s := client.Summarize(w, tk, time.Now())
		if want := string(agents.PhaseOf(tk.State, !tk.Accepted.IsZero())); s.Phase != want {
			t.Errorf("%s: phase %s, its State %s says %s", tk.ID, s.Phase, tk.State, want)
		}
	}
}
