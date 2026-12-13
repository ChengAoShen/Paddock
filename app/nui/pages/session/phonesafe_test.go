package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// On a phone every input at the foot of a screen or a sheet ends above
// what the system draws over the window's bottom (the home indicator, the
// keyboard), as the conversation's composer does; a dialog in the middle
// stays inside the window's width and above the keyboard.
func TestPhoneInputsAboveBottomInset(t *testing.T) {
	more := func(item ...string) func(*testing.T, *ui.Tester) {
		return func(t *testing.T, tt *ui.Tester) {
			if err := tt.Click("More"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.ChooseMenuItem(item...); err != nil {
				t.Fatalf("%v; menu %q", err, tt.Menu())
			}
		}
	}
	side := func(t *testing.T, tt *ui.Tester) {
		if tt.HasText("Side question") {
			if err := tt.Click("Side question"); err != nil {
				t.Fatal(err)
			}
			return
		}
		more("Side question")(t, tt)
	}
	cases := []struct {
		name, path string
		open       func(*testing.T, *ui.Tester)
		role       ui.Role
		last       string // the element at the foot that must clear the inset
	}{
		{"conversation", "/session/a-lead", nil, ui.RoleTextField, "Send a message"},
		{"secretary", "/session/" + client.MockSecretaryID, nil, ui.RoleTextField, "Send a message"},
		{"side question", "/session/a-lead", side, ui.RoleTextField, "Ask a side question"},
		{"side question's Ask", "/session/a-lead", side, ui.RoleButton, "Ask"}, // the box's foot
		{"add an agent", "/session/a-lead", more("Add an agent…"), ui.RoleButton, "Start"},
		{"review", "/session/a-backend", more("Review…"), ui.RoleDialog, "Review the changes"}, // the Codex group
		{"fork", "/session/a-lead", more("Fork…"), ui.RoleDialog, "Fork the conversation"},
		{"goal", "/session/a-backend", more("Set a goal…"), ui.RoleDialog, "Set a goal"},
	}
	// An iPhone 15's and an iPhone SE's: the top inset, the home indicator,
	// the keyboard up.
	for _, sz := range [][4]int{{390, 844, 47, 34}, {390, 844, 47, 336}, {320, 568, 20, 0}, {320, 568, 20, 216}} {
		{
			bottom := float32(sz[3])
			for _, tc := range cases {
				a, m := newApp(t, tc.path, true)
				m.SetSecretary(true)
				tt := ui.NewTester(a.PhoneView(tc.path), sz[0], sz[1])
				tt.SetInsets(float32(sz[2]), 0, bottom, 0)
				frames(tt, 3)
				if tc.open != nil {
					tc.open(t, tt)
					frames(tt, 3)
				}
				n, ok := tt.AccessByRole(tc.role, tc.last)
				if !ok {
					t.Fatalf("%s %v: no %q in %q", tc.name, sz, tc.last, tt.Texts())
				}
				b := n.Bounds
				if end := b.Y + b.H; end > float32(sz[1])-bottom {
					t.Errorf("%s %v, bottom inset %v: %q ends at %v, under the inset (from %v)", tc.name, sz, bottom, tc.last, end, float32(sz[1])-bottom)
				}
				if b.X < 0 || b.X+b.W > float32(sz[0]) {
					t.Errorf("%s %v: %q is wider than the window: %v", tc.name, sz, tc.last, b)
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
			}
		}
	}
}
