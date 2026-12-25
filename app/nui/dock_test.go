package nui_test

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// dockBackend is a backend with a terminal panel whose terminals are
// stand-ins.
type dockBackend struct {
	*nui.SourceBackend
	tabs   *ui.Signal[[]nui.DockTab]
	open   *ui.Signal[bool]
	popped []string
}

func (d *dockBackend) DockTabs() []nui.DockTab { return d.tabs.Get() }
func (d *dockBackend) DockOpen() bool          { return d.open.Get() }
func (d *dockBackend) SetDockOpen(o bool)      { d.open.Set(o) }
func (d *dockBackend) SelectDockTab(id string) {
	tabs := slices.Clone(d.tabs.Peek())
	for i := range tabs {
		tabs[i].Active = tabs[i].ID == id
	}
	d.tabs.Set(tabs)
	d.open.Set(true)
}
func (d *dockBackend) DockView(id string) {
	ui.Text("$ fastfetch  # "+id).Style(style.TextColor(style.Hex("#e5e5e5")), style.Padding(10))
}
func (d *dockBackend) CloseDockTab(id string) {
	d.tabs.Set(slices.DeleteFunc(slices.Clone(d.tabs.Peek()), func(t nui.DockTab) bool { return t.ID == id }))
}
func (d *dockBackend) PopOutDockTab(id string) { d.popped = append(d.popped, id); d.CloseDockTab(id) }
func (d *dockBackend) NewDockShell() {
	d.tabs.Set(append(slices.Clone(d.tabs.Peek()), nui.DockTab{ID: "new", Title: "Shell"}))
}

func newDockApp(t *testing.T, start string) (*nui.App, *dockBackend) {
	t.Helper()
	client.SetLanguage("en", true)
	sb := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { sb.Close() })
	b := &dockBackend{SourceBackend: sb, open: ui.NewSignal(true), tabs: ui.NewSignalFunc([]nui.DockTab{
		{ID: "a", Title: "Claude Code · Backend", Active: true}, {ID: "b", Title: "Shell · Studio Mac"}}, nil)}
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, b
}

func TestTerminalDock(t *testing.T) {
	nui.SetLang("en")
	a, b := newDockApp(t, "/board")
	tt := tester(t, a.View, 1440, 900)
	tt.Frame()
	for _, s := range []string{"Claude Code · Backend", "Shell · Studio Mac", "$ fastfetch  # a"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in %q", s, tt.Texts())
		}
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
