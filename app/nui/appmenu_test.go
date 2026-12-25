package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// menuBackend is a backend with the app's menu, as Windows and Linux have.
type menuBackend struct {
	*nui.SourceBackend
	ran []string
}

func (b *menuBackend) AppMenuItems() []nui.AppMenuItem {
	return []nui.AppMenuItem{
		{Label: "File", Sub: []nui.AppMenuItem{
			{Label: "New…", Keys: "Ctrl+N", Run: func() { b.ran = append(b.ran, "new") }},
			{Sep: true},
			{Label: "Exit", Run: func() { b.ran = append(b.ran, "exit") }},
		}},
		{Label: "Settings…", Keys: "Ctrl+,", Run: func() { b.ran = append(b.ran, "settings") }},
	}
}

// On Windows and Linux the top bar's ☰ opens the app's menu drawn in the
// window (not a system popup): its items with their shortcuts; an item
// runs its action and closes the menu; Escape and a click outside close
// it.
func TestAppMenuDrawn(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	defer nui.SetAppMenuOS("linux")()
	b := &menuBackend{SourceBackend: nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})}
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	t.Cleanup(a.Close)
	tt := tester(t, a.View, 1440, 900)
	frames := func() {
		for range 3 {
			tt.Frame()
		}
	}
	frames()
	open := func() {
		t.Helper()
		if err := tt.Click("Menu"); err != nil {
			t.Fatal(err)
		}
		frames()
		if !tt.HasText("Settings…") || !tt.HasText("Ctrl+,") || !tt.HasText("File") {
			t.Fatalf("the menu is not open: %q", tt.Texts())
		}
	}
	open()
	if err := tt.Click("Settings…"); err != nil {
		t.Fatal(err)
	}
	frames()
	if len(b.ran) != 1 || b.ran[0] != "settings" {
		t.Fatalf("ran %v", b.ran)
	}
	if tt.HasText("Ctrl+,") {
		t.Fatal("the menu stayed open after its item ran")
	}
	// a submenu's item
	open()
	if err := tt.Click("File"); err != nil {
		t.Fatal(err)
	}
	frames()
	if !tt.HasText("Ctrl+N") {
		t.Fatalf("no submenu: %q", tt.Texts())
	}
	if err := tt.Click("New…"); err != nil {
		t.Fatal(err)
	}
	frames()
	if len(b.ran) != 2 || b.ran[1] != "new" {
		t.Fatalf("ran %v", b.ran)
	}
	// Escape closes it
	open()
	tt.Key(0, ui.KeyEscape)
	frames()
	if tt.HasText("Ctrl+,") {
		t.Fatal("Escape left the menu open")
	}
	// a click outside closes it
	open()
	tt.ClickAt(ui.Point{X: 900, Y: 600})
	frames()
	if tt.HasText("Ctrl+,") {
		t.Fatal("a click outside left the menu open")
	}
	if len(b.ran) != 2 {
		t.Fatalf("closing ran %v", b.ran)
	}
}
