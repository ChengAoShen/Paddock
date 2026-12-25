package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// fakeTerm is a terminal that shows its name until it exits with code.
type fakeTerm struct {
	name string
	done chan struct{}
	code int
}

func (f *fakeTerm) View() ui.Element                   { return ui.Text(f.name) }
func (f *fakeTerm) Close()                             {}
func (f *fakeTerm) Done() <-chan struct{}              { return f.done }
func (f *fakeTerm) Exit() (int, bool)                  { return f.code, true }
func (f *fakeTerm) Readonly() bool                     { return false }
func (f *fakeTerm) Open(termSpec) (termSession, error) { return f, nil }

// The panel under the page follows the terminals: a tab as one opens, the
// terminal once it is there, why it ended, the panel minimized, a tab
// closed.
func TestTerminalPanelFollowsTheTerminals(t *testing.T) {
	t.Setenv("PADDOCK_LANG", "en")
	oldTerms, oldDesktop := terminals, desktop
	t.Cleanup(func() { terminals, desktop = oldTerms, oldDesktop })
	posts := make(chan func(), 64)
	d := &desktopShell{terms: map[string]*termWindow{}, rev: ui.NewSignal(0), update: func(fn func()) { posts <- fn }}
	desktop = d
	b := struct {
		*nui.SourceBackend
		nui.TerminalDock
	}{nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"}), nuiBackend{}}
	nui.SyncReads = true
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(func() { nui.SyncReads = false; a.Close(); b.Close() })
	tt := nuitest.Window(t, a.View, 1440, 900)
	next := func(n int) {
		t.Helper()
		for range n {
			select {
			case fn := <-posts:
				fn()
			case <-time.After(5 * time.Second):
				t.Fatal("the shell told nothing")
			}
		}
		nuitest.Settle(tt)
	}
	nuitest.Gone(t, tt, "New shell")

	one := &fakeTerm{name: "first terminal", done: make(chan struct{}), code: 3}
	terminals = one
	d.present("/1", "Shell", &termWindow{}, termSpec{}, nil)
	next(2) // the tab, then the terminal
	nuitest.Want(t, tt, "New shell", "Shell", "first terminal")
	nuitest.Gone(t, tt, "Connecting…")

	close(one.done)
	next(1)
	nuitest.Want(t, tt, "first terminal", "Exited (code 3).")

	two := &fakeTerm{name: "second terminal", done: make(chan struct{})}
	terminals = two
	d.present("/2", "Another", &termWindow{}, termSpec{}, nil)
	next(2)
	nuitest.Want(t, tt, "Shell", "Another", "second terminal")
	nuitest.Gone(t, tt, "first terminal")

	nuitest.Click(t, tt, "Minimize")
	next(1)
	nuitest.Gone(t, tt, "second terminal")
	nuitest.Click(t, tt, "Show terminals")
	next(1)
	nuitest.Want(t, tt, "second terminal")

	d.closeTerm(d.terms["/2"])
	next(1)
	nuitest.Want(t, tt, "first terminal")
	nuitest.Gone(t, tt, "Another", "second terminal")
	if u := tt.Untracked(); len(u) != 0 {
		t.Errorf("read once: %v", u)
	}

	// Popped out, the window's own view shows it, with the way back.
	w := nuitest.Window(t, d.terms["/1"].windowView, 960, 600)
	nuitest.Want(t, w, "Back to the panel", "first terminal", "Exited (code 3).")
}

// On Windows and Linux the main window takes the menu's shortcuts.
func TestWindowTakesTheMenusShortcuts(t *testing.T) {
	old := mainShortcuts
	t.Cleanup(func() { mainShortcuts = old })
	ran := 0
	mainShortcuts = []shortcut{{ui.Cmd, ui.KeyJ, func() { ran++ }}}
	tt := nuitest.Window(t, withShortcuts(func() { ui.Text("page") }), 300, 200)
	tt.Key(ui.Cmd, ui.KeyJ)
	if ran != 1 {
		t.Errorf("⌘J ran %d times", ran)
	}
}
