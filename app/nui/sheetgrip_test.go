package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
)

// A phone's sheets close with a swipe down from their top edge: a drawn
// menu (the mode pill's) and a dialog sheet (the new conversation); a
// short swipe leaves them open.
func TestSheetSwipeCloses(t *testing.T) {
	open := func(t *testing.T, path, button string) (*ui.Tester, func()) {
		m := sample.New(false)
		pl := nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"}
		b := nui.NewSourceBackend(m, pl)
		a := nui.New(b, nui.Options{Start: path, Sync: true})
		tt := ui.NewTesterWith(a.PhoneView(path), 390, 844, ui.TesterOptions{})
		for range 4 {
			tt.Frame()
		}
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			tt.Frame()
		}
		return tt, func() { a.Close(); b.Close() }
	}
	swipe := func(tt *ui.Tester, dy float32) {
		r, ok := tt.Find(nui.T("Drag down to close"))
		if !ok {
			t.Fatal("no handle")
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.Press(x, y)
		tt.Frame()
		for i := float32(1); i <= 6; i++ {
			tt.Advance(50e6)
			tt.Move(x, y+dy*i/6)
			tt.Frame()
		}
		tt.Release(x, y+dy)
		for range 4 {
			tt.Frame()
		}
	}

	t.Run("menu", func(t *testing.T) {
		tt, done := open(t, "/session/a-backend", "Ask before changes")
		defer done()
		if tt.Menu() == nil {
			t.Fatal("the mode menu did not open")
		}
		swipe(tt, 30)
		if tt.Menu() == nil {
			t.Fatal("a short swipe closed the menu")
		}
		swipe(tt, 200)
		if m := tt.Menu(); m != nil {
			t.Fatalf("the menu is still open: %v", m)
		}
	})
	t.Run("dialog", func(t *testing.T) {
		tt, done := open(t, "/board", "New")
		defer done()
		if err := tt.Click("New conversation"); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			tt.Frame()
		}
		if !tt.HasText("Start") {
			t.Fatal("the new conversation sheet did not open")
		}
		swipe(tt, 200)
		if tt.HasText("Start") {
			t.Fatal("the sheet is still open")
		}
	})
}
