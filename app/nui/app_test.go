package nui_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// The tests of this package draw the frame over pages of their own, so
// that they need none of the real ones (package pages, tested there).
func init() {
	for _, head := range []string{"home", "board", "sessions", "session", "quotas", "routing", "agents", "library", "devices", "settings", "plan", "reports", "deliverables", "me"} {
		nui.Register(nui.PageDef{Head: head, Title: map[string]string{"settings": "Settings", "library": "Extensions"}[head], OwnStage: head == "board" || head == "session", View: stubPage})
	}
}

// stubPage is a page with what a refresh must leave alone: a field, a long
// list scrolled, and what the workspace says.
func stubPage(p *nui.Page) {
	nui.PageHead("page "+p.Head, "", nil)
	ui.TextInput(ui.NewSignal("")).Placeholder("note").Label("note")
	ui.Text(nui.Pick(p, func(w *client.Workspace) string { return "hub " + w.Hub.Name }))
	for i := range 60 {
		ui.Textf("line %d", i).Style(s.Height(30), s.NoShrink(true))
	}
}

// newApp is the App over the sample workspace (standing still), loading
// synchronously so that a Tester sees the data at once.
func newApp(t *testing.T, start string) (*nui.App, *nui.SourceBackend) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, b
}

// window is the desktop window over a, checked as it closes: nothing in it
// read a signal once, wrote one while it was made, or left a memo behind.
func window(t *testing.T, a *nui.App, w, h float32) *ui.Tester {
	t.Helper()
	return tester(t, a.View, w, h)
}

func tester[N int | float32](t *testing.T, view func(), w, h N) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(view, float32(w), float32(h))
	t.Cleanup(func() {
		sound(t, tt)
		tt.Close()
	})
	tt.Frame()
	tt.Frame()
	return tt
}

func sound(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for what, at := range map[string][]string{"read once": tt.Untracked(), "written while made": tt.OwnedWrites(), "effects that follow nothing": tt.StaticEffects()} {
		if len(at) > 0 {
			t.Errorf("%s: %q", what, at)
		}
	}
	if m := tt.DisposedMemos(); len(m) > 0 {
		t.Errorf("memos used after they went: %v", m)
	}
}

// shot writes a picture when NUI_SHOTS names a folder.
func shot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func settle(tt *ui.Tester) { tt.Advance(time.Second) }

func frames(tt *ui.Tester, n int) {
	for range n {
		tt.Frame()
	}
}

func click(t *testing.T, tt *ui.Tester, what string) {
	t.Helper()
	if err := tt.Click(what); err != nil {
		t.Fatal(err)
	}
}

// choose opens el's right-click menu and chooses the item at path, through
// its submenus.
func choose(t *testing.T, tt *ui.Tester, el string, path ...string) {
	t.Helper()
	if err := tt.RightClick(el); err != nil {
		t.Fatal(err)
	}
	for _, item := range path {
		click(t, tt, item)
	}
}

// memState is a backend that keeps the frame's own state between Apps.
type memState struct {
	*nui.SourceBackend
	b []byte
}

func (m *memState) LoadUIState() []byte        { return m.b }
func (m *memState) SaveUIState(b []byte) error { m.b = b; return nil }
