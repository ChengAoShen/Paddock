package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The side panel of a conversation has a ✕, Escape and ⌘W close it; a
// deliverable card shows its file there.

func openChanges(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("Changes · 5"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !side || !tt.HasText("Checkpoints") {
		t.Fatalf("the panel is not open: %v %q", side, tt.Texts())
	}
}

func TestSidePanelCloseButton(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	openChanges(t, tt)
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if side || tt.HasText("Checkpoints") {
		t.Errorf("the panel is still open: %v", side)
	}
}

func TestSidePanelEscapeDoesNotStopTheTurn(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	openChanges(t, tt)
	if d := detail(t, m, "a-lead"); !d.Busy && d.Agent.Status != client.StatusRunning {
		t.Skip("the sample conversation is not running")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if side {
		t.Error("Escape left the panel open")
	}
	if d := detail(t, m, "a-lead"); d.Agent.Status != client.StatusRunning && !d.Busy {
		t.Errorf("Escape stopped the turn: %v", d.Agent.Status)
	}
	tt.Key(0, ui.KeyEscape) // none open now: the turn stops
	tt.Frame()
	if d := detail(t, m, "a-lead"); d.Agent.Status == client.StatusRunning {
		t.Errorf("the second Escape did not stop the turn")
	}
}

func TestSidePanelCmdW(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	openChanges(t, tt)
	// The shell's ⌘W: the panel first, and only then the column or window.
	if !closeSideOrColumn(a) || side {
		t.Fatalf("⌘W did not close the panel: %v", side)
	}
	if closeSideOrColumn(a) {
		t.Error("⌘W with nothing open claimed to close something")
	}
	tt.Frame()
	openChanges(t, tt)
	tt.Key(ui.Cmd, ui.KeyW) // the page's own, where the menu bar does not take it
	tt.Frame()
	if side {
		t.Error("the page's ⌘W left the panel open")
	}
}

func TestDeliverableCardOpensSideViewer(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1600, 5000) // tall: the whole conversation is in view
	tt.Frame()
	if err := tt.Click("Design notes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/session/a-lead" {
		t.Fatalf("the card navigated to %q", got)
	}
	if !side || sideFile != "d-notes" {
		t.Fatalf("the viewer is not open: %v %q", side, sideFile)
	}
	for _, s := range []string{"Open in Deliverables", "Close", "docs/passkey-design.md"} {
		if _, ok := tt.Find(s); !ok && !tt.HasText(s) {
			t.Errorf("no %q in the viewer: %q", s, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if side || sideFile != "" {
		t.Errorf("Escape left the viewer: %v %q", side, sideFile)
	}
	if err := tt.Click("Design notes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Open in Deliverables"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/deliverables/d-notes" {
		t.Errorf("opened %q", got)
	}
}
