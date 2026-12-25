package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// The side panel of a conversation has a ✕, Escape and ⌘W close it; a
// deliverable card shows its file there.

func openChanges(a *nui.App, t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("Changes · 5"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !sideShows(a) || !tt.HasText("Checkpoints") {
		t.Fatalf("the panel is not open: %v %q", sideShows(a), tt.Texts())
	}
}

func TestSidePanelCloses(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1600, 900)
	tt.Frame()
	openChanges(a, t, tt)
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if sideShows(a) || tt.HasText("Checkpoints") {
		t.Errorf("the panel is still open: %v", sideShows(a))
	}
	openChanges(a, t, tt)
	// The shell's ⌘W: the panel first, and only then the column or window.
	if !closeSideOrColumn(a) || sideShows(a) {
		t.Fatalf("⌘W did not close the panel: %v", sideShows(a))
	}
	if closeSideOrColumn(a) {
		t.Error("⌘W with nothing open claimed to close something")
	}
	tt.Frame()
	openChanges(a, t, tt)
	tt.Key(ui.Cmd, ui.KeyW) // the page's own, where the menu bar does not take it
	tt.Frame()
	if sideShows(a) {
		t.Error("the page's ⌘W left the panel open")
	}
}

func TestDeliverableCardOpensSideViewer(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1600, 5000) // tall: the whole conversation is in view
	tt.Frame()
	if err := tt.Click("Design notes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/session/a-lead" {
		t.Fatalf("the card navigated to %q", got)
	}
	if panelsOf(a).side.Peek() != "d-notes" {
		t.Fatalf("the viewer is not open: %q", panelsOf(a).side.Peek())
	}
	for _, s := range []string{"Open in Deliverables", "Close", "docs/passkey-design.md"} {
		if _, ok := tt.Find(s); !ok && !tt.HasText(s) {
			t.Errorf("no %q in the viewer: %q", s, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if sideShows(a) {
		t.Errorf("Escape left the viewer: %q", panelsOf(a).side.Peek())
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
