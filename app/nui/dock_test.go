package nui_test

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// dockBackend is a backend with a terminal panel whose terminals are
// stand-ins.
type dockBackend struct {
	*nui.SourceBackend
	tabs   []nui.DockTab
	open   bool
	popped []string
}

func (d *dockBackend) DockTabs() []nui.DockTab { return d.tabs }
func (d *dockBackend) DockOpen() bool          { return d.open && len(d.tabs) > 0 }
func (d *dockBackend) SetDockOpen(o bool)      { d.open = o }
func (d *dockBackend) SelectDockTab(id string) {
	for i := range d.tabs {
		d.tabs[i].Active = d.tabs[i].ID == id
	}
	d.open = true
}
func (d *dockBackend) DockView(c *ui.Context, id string) {
	ui.Text(c, "$ fastfetch  # "+id).TextColor(ui.Hex("#e5e5e5")).Padding(10)
}
func (d *dockBackend) CloseDockTab(id string) {
	d.tabs = slices.DeleteFunc(d.tabs, func(t nui.DockTab) bool { return t.ID == id })
}
func (d *dockBackend) PopOutDockTab(id string) { d.popped = append(d.popped, id); d.CloseDockTab(id) }
func (d *dockBackend) NewDockShell() {
	d.tabs = append(d.tabs, nui.DockTab{ID: "new", Title: "Shell"})
}

func newDockApp(t *testing.T, start string) (*nui.App, *dockBackend) {
	t.Helper()
	client.Language, client.EnglishRoles = "en", true
	sb := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { sb.Close() })
	b := &dockBackend{SourceBackend: sb, open: true, tabs: []nui.DockTab{
		{ID: "a", Title: "Claude Code · Backend", Active: true}, {ID: "b", Title: "Shell · Studio Mac"}}}
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, b
}

func TestTerminalDock(t *testing.T) {
	nui.SetLang("en")
	a, b := newDockApp(t, "/board")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	for _, s := range []string{"Claude Code · Backend", "Shell · Studio Mac", "$ fastfetch  # a"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in %q", s, tt.Texts())
		}
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		tt2 := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{Dark: true})
		tt2.SetScale(2)
		tt2.Frame()
		tt2.Frame()
		f, _ := os.Create(filepath.Join(dir, "native-dock-dark.png"))
		png.Encode(f, tt2.Image())
		f.Close()
	}
	if err := tt.Click("Shell · Studio Mac"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("$ fastfetch  # b") {
		t.Fatalf("tab not switched: %q", tt.Texts())
	}
	if err := tt.Click("Minimize"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("$ fastfetch  # b") || !tt.HasText("Claude Code · Backend") {
		t.Fatalf("minimized: %q", tt.Texts())
	}
	if err := tt.Click("Show terminals"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Open in its own window"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(b.popped) != 1 || b.popped[0] != "b" {
		t.Fatalf("popped %v", b.popped)
	}
}
