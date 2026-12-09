package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// On a phone the Sample chip shares the first row of the Board and of
// Subscriptions with their button (New team, Add), not a row of its own;
// a page without such a row keeps the chip on its own row.
func TestPhoneSampleChipSharesRow(t *testing.T) {
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
	b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, Phone: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(a.Close)
	for _, c := range []struct{ path, button string }{{"/board", "New team"}, {"/quotas", "Add subscription"}, {"/me", ""}} {
		// 560 wide, not a phone's 402: with no system bar the tester's page
		// draws its own large title in this row (a phone's system draws it),
		// and with Linux's wider font the three did not fit in 402.
		tt := ui.NewTester(a.PhoneView(c.path), 560, 2000)
		tt.Frame()
		tt.Frame()
		chip, ok := tt.AccessByRole(ui.RoleButton, "Sample workspace")
		if !ok {
			t.Fatalf("%s: no Sample chip in %q", c.path, tt.Texts())
		}
		if c.button == "" {
			continue
		}
		btn, ok := tt.AccessByRole(ui.RoleButton, c.button)
		// The page's data can arrive a frame or two later than the page (it
		// did on Linux): the button is there, not yet laid out.
		for i := 0; i < 20 && ok && btn.Bounds.W == 0; i++ {
			tt.Frame()
			btn, ok = tt.AccessByRole(ui.RoleButton, c.button)
			chip, _ = tt.AccessByRole(ui.RoleButton, "Sample workspace")
		}
		if !ok {
			t.Fatalf("%s: no %q in %q", c.path, c.button, tt.Texts())
		}
		mid := func(r ui.Rect) float32 { return r.Y + r.H/2 }
		if d := mid(chip.Bounds) - mid(btn.Bounds); d > 4 || d < -4 {
			t.Errorf("%s: the chip %v and %q %v are not on one row", c.path, chip.Bounds, c.button, btn.Bounds)
		}
	}
}
