package session

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A worktree conversation's ⋯ › More has archive, delete and pin; pin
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
	if err := tt.ChooseMenuItem("More", "Pin worktree"); err != nil {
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
	if err := tt.ChooseMenuItem("More", "Archive worktree"); err != nil {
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
