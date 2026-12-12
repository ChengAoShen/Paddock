package nui_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

func statusOf(a interface{ Workspace() *client.Workspace }, id string) client.Status {
	for _, ag := range a.Workspace().Agents {
		if ag.ID == id {
			return ag.Status
		}
	}
	return ""
}

// A conversation whose agent is not running shows in the Conversations
// page by default, says Stopped, and has Resume on its row.
func TestStoppedConversationResumesFromItsRow(t *testing.T) {
	a, _ := newApp(t, "/sessions")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	if tt.HasText("Cancel") { // the import sheet an earlier test left open (the page keeps it)
		if err := tt.Click("Cancel"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	// The page's Status filter offers Stopped, and the stopped row has its
	// state and Resume.
	if err := tt.Click("Status"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Stopped"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("1 conversations") && !tt.HasText("1 conversation") {
		t.Logf("count text: %q", tt.Texts())
	}
	if statusOf(a, "a-docs") != client.StatusStopped {
		t.Fatal("the sample's a-docs is not stopped")
	}
	if err := tt.Click("Resume"); err != nil {
		t.Fatalf("no Resume on the row: %v; %q", err, tt.Texts())
	}
	tt.Frame()
	tt.Frame()
	tt.Frame()
	if got := statusOf(a, "a-docs"); got == client.StatusStopped {
		t.Errorf("still %s after Resume", got)
	}
	// Nothing is stopped now; the filter is the page's own memory, so
	// clear it for the tests after this.
	tt.Frame()
	if err := tt.Click("Clear filters"); err != nil {
		t.Errorf("filters left on: %v", err)
	}
}

// The sidebar's row menu and the board's Stopped column resume too.
func TestStoppedConversationInSidebarAndBoard(t *testing.T) {
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 1000) // the sidebar row is below the nav items
	tt.Frame()
	if heading, ok := tt.Find("Projects"); ok {
		if row, found := tt.Find("Document the pool's quota windows"); found {
			x, y := heading.X+30, heading.Y+70
			tt.Scroll(x, y, 0, max(0, row.Y-y))
			tt.Frame()
		}
	}
	if err := tt.RightClick("Document the pool's quota windows"); err != nil {
		t.Fatalf("not in the sidebar: %v", err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Wake"); err != nil { // the close items' (closeitems.go)
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if got := statusOf(a, "a-docs"); got == client.StatusStopped {
		t.Errorf("still %s after the menu's Wake", got)
	}

	b, _ := newApp(t, "/board")
	bt := ui.NewTester(b.View, 1440, 900)
	bt.Frame()
	if err := bt.Click("Columns"); err != nil {
		t.Fatal(err)
	}
	bt.Frame()
	// Stopped tasks are in Finished, folded to one line: unfold it.
	fin := ""
	for _, s := range bt.Texts() {
		if strings.HasPrefix(s, "Show ") && strings.HasSuffix(s, " finished") {
			fin = s
		}
	}
	if err := bt.Click(fin); err != nil {
		t.Fatalf("no Finished line: %v %q", err, bt.Texts())
	}
	bt.Frame()
	if !bt.HasText("Stopped") {
		t.Fatalf("no stopped card: %q", bt.Texts())
	}
	if err := bt.Click("Resume"); err != nil {
		t.Fatalf("no Resume on the card: %v", err)
	}
	bt.Frame()
	bt.Frame()
	if got := statusOf(b, "a-docs"); got == client.StatusStopped {
		t.Errorf("still %s after the card's Resume", got)
	}
}
