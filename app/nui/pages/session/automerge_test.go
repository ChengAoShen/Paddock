package session

import (
	"context"
	"slices"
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

func autoMergeLine(menu []string) string {
	for _, s := range menu {
		if strings.HasPrefix(s, "Auto-merge") {
			return s
		}
	}
	return ""
}

// A team lead's ⋯ has the team's auto-merge, following the Hub until set;
// a member's has none; choosing On reaches the Hub and shows in the line.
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
	if l := autoMergeLine(tt.Menu()); l != "" {
		t.Errorf("%q in a member's menu", l)
	}

	a.Go("/session/" + lead.ID)
	tt = ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if l := autoMergeLine(tt.Menu()); l != "Auto-merge: follow the Hub" {
		t.Fatalf("lead's menu: %q", tt.Menu())
	}

	on := true
	if err := m.SetTeamAutoMerge(context.Background(), lead.TaskID, &on); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if len(tt.Menu()) == 0 { // the menu closed with the change: open it again
		if err := tt.Click("More"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if l := autoMergeLine(tt.Menu()); l != "Auto-merge: on for this team" {
		t.Errorf("after On: %q", tt.Menu())
	}
	if slices.Contains(tt.Menu(), "Auto-merge: follow the Hub") {
		t.Error("still following the Hub")
	}
}
