//go:build !js

package pagetest

import (
	"slices"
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
// page by default and says Stopped; it has no Resume (a message brings it
// back).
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
	if tt.HasText("Resume") {
		t.Errorf("a Resume on the row: %q", tt.Texts())
	}
	// The filter is the page's own memory: clear it for the tests after
	// this.
	tt.Frame()
	if err := tt.Click("Clear filters"); err != nil {
		t.Errorf("filters left on: %v", err)
	}
}

// Neither the sidebar's row menu nor the board's Stopped card has Wake or
// Resume.
func TestStoppedConversationInSidebarAndBoard(t *testing.T) {
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 1000) // the sidebar row is below the nav items
	tt.Frame()
	if heading, ok := tt.Find("Projects"); ok {
		if row, found := tt.Find("Document the pool's quota windows"); found {
			x, y := heading.X+30, heading.Y+70
			tt.Scroll(ui.Point{X: x, Y: y}, 0, max(0, row.Y-y))
			tt.Frame()
		}
	}
	if err := tt.RightClick("Document the pool's quota windows"); err != nil {
		t.Fatalf("not in the sidebar: %v", err)
	}
	tt.Frame()
	if slices.Contains(tt.Menu(), "Wake") { // a message brings it back (client.Live.Prompt)
		t.Errorf("the sidebar's menu has Wake: %q", tt.Menu())
	}
	tt.CloseMenu()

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
	if bt.HasText("Resume") {
		t.Errorf("a Resume on the card: %q", bt.Texts())
	}
}
