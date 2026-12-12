package session

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// leadAndWorker finds a team of the sample with a lead and a worker.
func leadAndWorker(t *testing.T, m *client.Mock) (lead, worker client.Agent) {
	t.Helper()
	w, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range w.Agents {
		if a.Role != client.RoleLead {
			continue
		}
		for _, b := range w.Agents {
			if b.TaskID == a.TaskID && b.Role == client.RoleWorker {
				return a, b
			}
		}
	}
	t.Fatal("the sample has no team with a lead and a worker")
	return
}

// A team lead's ⋯ › More has the team's auto-merge (follow the Hub, on,
// off); a member's has none; choosing On reaches the Hub.
func TestAutoMergeInLeadMenu(t *testing.T) {
	a, m := newApp(t, "/session/x", false)
	lead, worker := leadAndWorker(t, m)

	a.Go("/session/" + worker.ID)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("More", "Follow the Hub's setting"); err == nil || !strings.Contains(err.Error(), "has no item") {
		t.Errorf("a member's More has the team's auto-merge: %v", err)
	}

	a.Go("/session/" + lead.ID)
	tt = ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if d := detail(t, m, lead.ID); d.Task.AutoMerge != nil {
		t.Fatalf("the sample team sets auto-merge: %v", *d.Task.AutoMerge)
	}
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("More", "On"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if d := detail(t, m, lead.ID); d.Task.AutoMerge == nil || !*d.Task.AutoMerge {
		t.Errorf("On did not reach the Hub: %v", d.Task.AutoMerge)
	}
}
