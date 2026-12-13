package session

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A worktree conversation's ⋯ has, in its More group's Worktree submenu, archive, delete and pin; pin
// and archive reach the Hub.
func TestWorktreeMenu(t *testing.T) {
	a, m := newApp(t, "/session/x", false)
	_, worker := leadAndWorker(t, m)
	if d := detail(t, m, worker.ID); !d.Agent.Worktree {
		t.Skipf("the sample's worker %s has no worktree (branch %q)", worker.ID, d.Agent.Branch)
	}
	a.Go("/session/" + worker.ID)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	open := func() {
		t.Helper()
		if err := tt.Click("More"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	open()
	if err := tt.ChooseMenuItem("Worktree", "Pin worktree"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	ctx := context.Background()
	if st, _ := m.SessionWorktree(ctx, worker.ID); !st.Pinned {
		t.Fatal("pin did not reach the Hub")
	}
	open()
	if err := tt.ChooseMenuItem("Worktree", "Archive worktree"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if st, _ := m.SessionWorktree(ctx, worker.ID); st.Exists || !st.BranchExists {
		t.Fatalf("archive: %+v", st)
	}
	var _ client.WorktreeAPI = m
}

// The worktree's three lines are one submenu in the ⋯, not three lines of
// it (SPEC §4: about twelve lines).
func TestWorktreeOneLine(t *testing.T) {
	a, m := newApp(t, "/session/x", false)
	_, worker := leadAndWorker(t, m)
	if d := detail(t, m, worker.ID); !d.Agent.Worktree {
		t.Skip("the sample's worker has no worktree")
	}
	a.Go("/session/" + worker.ID)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := tt.Menu()
	if !slices.Contains(menu, "Worktree") {
		t.Errorf("no Worktree submenu: %q", menu)
	}
	for _, s := range []string{"Archive worktree", "Delete worktree", "Pin worktree"} {
		if slices.Contains(menu, s) {
			t.Errorf("%q a line of the ⋯ itself: %q", s, menu)
		}
	}
}
