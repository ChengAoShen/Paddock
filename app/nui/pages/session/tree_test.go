package session

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A right-click on a row of the agent tree opens the menu the sidebar's
// row opens (App.NodeMenu).
func TestTreeRowRightClickMenu(t *testing.T) {
	a, _ := newAppOn(t, idle, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	var at *ui.AccessInfo
	for _, x := range tt.AccessAll() {
		if strings.HasPrefix(x.Name, "Coordinator · Claude Code") && x.Bounds.X > 200 {
			x := x
			at = &x
			break
		}
	}
	if at == nil {
		t.Fatalf("no tree row: %q", tt.Texts())
	}
	tt.RightClickAt(at.Bounds.X+at.Bounds.W/3, at.Bounds.Y+at.Bounds.H/2)
	tt.Frame()
	menu := tt.Menu()
	for _, want := range []string{nui.T("Rename…"), nui.T("Export…")} {
		if !slices.Contains(menu, want) {
			t.Errorf("no %q in %q", want, menu)
		}
	}
	if dir := os.Getenv("CONV_SHOTS"); dir != "" {
		tt.SetScale(2)
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, "tree-menu.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		png.Encode(f, tt.Image())
	}
}

// The conversation that took over another's starts with a line that opens
// the earlier one.
func TestHandedOverLine(t *testing.T) {
	cur := client.Agent{ID: "new", Name: "Lead", Role: client.RoleLead, ProgramName: "Codex"}
	old := client.Agent{ID: "old", Name: "Lead", Role: client.RoleHistory, ParentID: "new", HandedTo: "new", ProgramName: "Claude Code"}
	got := handedFrom(&client.SessionDetail{Agent: cur}, &client.Workspace{Agents: []client.Agent{cur, old}})
	if len(got) != 1 || got[0].ID != "old" {
		t.Fatalf("handedFrom = %+v", got)
	}
	if got := handedFrom(&client.SessionDetail{Agent: old}, &client.Workspace{Agents: []client.Agent{cur, old}}); len(got) != 0 {
		t.Errorf("the history has a line too: %+v", got)
	}
}

// A lead handed off is the history of the one that took over, not a
// second lead above it in the tree: an older Hub's record (the new lead
// under the old) and a new one's (the history under the new lead).
func TestTreeLeavesHistoryOut(t *testing.T) {
	cur := client.Agent{ID: "new", Name: "Lead", Role: client.RoleLead, ParentID: "old"}
	old := client.Agent{ID: "old", Name: "Lead", Role: client.RoleLead, HandedTo: "new"}
	kid := client.Agent{ID: "kid", Name: "Worker", Role: client.RoleWorker, ParentID: "new"}
	hist := client.Agent{ID: "h", Name: "Lead", Role: client.RoleHistory, ParentID: "new2"}
	cur2 := client.Agent{ID: "new2", Name: "Lead", Role: client.RoleLead}
	for _, tc := range []struct {
		all  []client.Agent
		me   client.Agent
		want []string
	}{
		{[]client.Agent{old, cur, kid}, cur, []string{"new", "kid"}},
		{[]client.Agent{hist, cur2}, cur2, []string{"new2"}},
	} {
		d := &client.SessionDetail{Agent: tc.me}
		var got []string
		for _, r := range treeRows(d, &client.Workspace{Agents: tc.all}) {
			got = append(got, r.a.ID)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("rows %v, want %v", got, tc.want)
		}
	}
}
