package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
)

// On a phone Chat | Changes is in the header's row, on the centre line of
// its side question and ⋯, with no row of its own above it; a long name
// gives way to them, at 390 and at 320 wide (where the side question
// goes to the ⋯).
func TestPhoneSwitchInHeadRow(t *testing.T) {
	long := "A very long agent name that cannot fit in the row"
	for _, w := range []int{390, 375, 320} {
		a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
			return with{m, func(d *client.SessionDetail) { d.Agent.Name = long }}
		}, "/session/a-lead", true)
		tt := ui.NewTester(a.PhoneView("/session/a-lead"), w, 844)
		tt.SetInsets(47, 0, 34, 0)
		frames(tt, 3)
		find := func(role ui.Role, name string) ui.Rect {
			for _, r := range []ui.Role{role, ui.RoleMenuButton, ui.RolePopUpButton} {
				if n, ok := tt.AccessByRole(r, name); ok {
					return n.Bounds
				}
			}
			t.Fatalf("%d: no %q in %q", w, name, tt.Texts())
			return ui.Rect{}
		}
		chat, changes, more := find(ui.RoleRadio, "Chat"), find(ui.RoleRadio, "Changes"), find(ui.RoleButton, "More")
		mid := func(r ui.Rect) float32 { return r.Y + r.H/2 }
		if d := mid(chat) - mid(more); d > 1 || d < -1 {
			t.Errorf("%d: the switch's centre %v, the ⋯'s %v: not one row", w, mid(chat), mid(more))
		}
		if w >= 360 {
			if side := find(ui.RoleButton, "Side question"); mid(side)-mid(chat) > 1 || mid(chat)-mid(side) > 1 || side.X < changes.X+changes.W {
				t.Errorf("%d: side question %v, switch %v", w, side, changes)
			}
		}
		if more.X+more.W > float32(w) || changes.X+changes.W > more.X {
			t.Errorf("%d: the controls overflow: switch %v, ⋯ %v", w, changes, more)
		}
		// The state pill follows the name: where it shows whole before the
		// switch, the name was cut for it.
		pill, ok := tt.Find("Running")
		if !ok {
			t.Fatalf("%d: no state", w)
		}
		if pill.X+pill.W > chat.X {
			t.Errorf("%d: the name and its state (%v) run under the switch %v", w, pill, chat)
		}
		// The state is under the name (beside the switch the name had no
		// room), the name whole above it.
		if mid(pill) <= mid(chat) || mid(pill)-mid(chat) > 24 {
			t.Errorf("%d: the state (%v) is not on the line under the name, beside the switch (%v)", w, mid(pill), mid(chat))
		}
	}
}
