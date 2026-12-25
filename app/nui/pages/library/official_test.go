package library

import (
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// Official extensions is the first tab, and the one the page opens on; a
// ?tab= link lands on its tab.
func TestExtensionsDefaultsToOfficial(t *testing.T) {
	_, tt := extApp(t, "/library", nil)
	has(t, tt, "Browser")
	nuitest.Gone(t, tt, "Search skills and MCP servers")
	last := -1
	for _, want := range []string{"Official extensions", "Skills", "MCP", "Installed"} {
		r, ok := tt.Find(want)
		if !ok || int(r.X) <= last {
			t.Errorf("tab %q at %v, after %d", want, r, last)
		}
		last = int(r.X)
	}
	_, tt = extApp(t, "/library?tab=skill", nil)
	has(t, tt, "Search skills and MCP servers")
}

// The browser and the person's everyday Chrome are one card, which says
// how each is doing; Open and the card itself go to the browser's page
// inside Extensions, and the way back returns to the tab.
func TestOfficialExtensions(t *testing.T) {
	for _, press := range []string{"Open: Browser", "A Chrome your agents use; sign in once and they reuse it"} {
		a, _ := nuitest.App(t, sample.New(false), "en", "/library")
		tt := nuitest.Window(t, a.View, 1440, 1000)
		has(t, tt, "Browser", "Dedicated Chrome", "Everyday Chrome", "Team tools", "Built in", "Delegate", "Messages", "Reports", "Programs here that get them:")
		nuitest.Gone(t, tt, "Chrome extension", "Three steps")
		nuitest.Click(t, tt, press)
		if p := a.Router.Path(); p != "/library/browser" {
			t.Fatalf("%q went to %s", press, p)
		}
		has(t, tt, "Let agents use this browser", "Details")
		nuitest.Gone(t, tt, "Official extensions")
		nuitest.Click(t, tt, "Back to Extensions")
		if p := a.Router.Path(); p != "/library" {
			t.Fatalf("back at %s", p)
		}
		has(t, tt, "Official extensions")
	}
}

// A device that may not change the Hub sees no Import.
func TestImportNeedsFull(t *testing.T) {
	a, _ := nuitest.App(t, viewOnly{sample.New(false)}, "en", "/library?tab=mcp")
	tt := nuitest.Window(t, a.View, 1440, 1000)
	nuitest.Gone(t, tt, "Import")
}
