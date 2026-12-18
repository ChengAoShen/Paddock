package home

import (
	"os"
	"path/filepath"
	"testing"

	"paddock/app/nui/newmenu"
	"paddock/app/nui/nuitest"
)

// The Overview's New opens the "＋ New" menu under the button; Open a
// folder opens the folder browser, and Cancel there goes back to the menu
// (no typed-path form left behind).
// NUI_SHOTS=<dir> saves each step.
func TestOverviewNewProject(t *testing.T) {
	a, _, tt := botOnHome(t)
	dir := os.Getenv("NUI_SHOTS")
	shot := func(name string) {
		if dir != "" {
			tt.SetScale(2)
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, name), tt.Image())
		}
	}
	if err := tt.Click("New"); err != nil { // the Overview's own New (0.0.23, E4)
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	shot("9-newproject-menu.png")
	if !newmenu.IsOpen(a) || !tt.HasText("Open a folder…") {
		t.Fatalf("menu open %v: %q", newmenu.IsOpen(a), tt.Texts())
	}
	if err := tt.Click("Open a folder…"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	shot("9-newproject-browser.png")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	for range 4 {
		tt.Frame()
	}
	shot("9-newproject-after-cancel.png")
	// Back to the New menu (0.0.23, C10), with no path form.
	if !newmenu.IsOpen(a) || !tt.HasText("Open a folder…") || tt.HasText("~/Projects/my-app") {
		t.Fatalf("closing the browser: not back to the menu, or its path form shows: %q", tt.Texts())
	}
}
