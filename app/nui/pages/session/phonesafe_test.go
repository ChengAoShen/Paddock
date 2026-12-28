package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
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
			if err := clickAll(tt, item...); err != nil {
				t.Fatalf("%v; menu %q", err, tt.Texts())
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
	type foot struct {
		role ui.AccessRole
		name string
	}
	cases := []struct {
		name, path string
		open       func(*testing.T, *ui.Tester)
		last       []foot // the elements at the foot that must clear the inset
	}{
		{"conversation", "/session/a-lead", nil, []foot{{ui.RoleTextField, "Send a message"}}},
		{"secretary", "/session/" + sample.MockSecretaryID, nil, []foot{{ui.RoleTextField, "Send a message"}}},
		{"side question", "/session/a-lead", side, []foot{{ui.RoleTextField, "Ask a side question"}, {ui.RoleButton, "Ask"}}}, // Ask: the box's foot
		{"add an agent", "/session/a-lead", more("Add an agent…"), []foot{{ui.RoleButton, "Start"}}},
		{"review", "/session/a-backend", more("Review…"), []foot{{ui.RoleButton, "Start review"}}}, // the Codex group
		{"fork", "/session/a-lead", more("More", "Fork…"), []foot{{ui.RoleButton, "Fork"}}},
		{"goal", "/session/a-backend", more("More", "Set a goal…"), []foot{{ui.RoleButton, "Set goal"}}},
	}
	// An iPhone 15's and an iPhone SE's: the top inset, the home indicator,
	// the keyboard up. -short keeps the keyboard up, the higher inset.
	sizes := [][4]int{{390, 844, 47, 34}, {390, 844, 47, 336}, {320, 568, 20, 0}, {320, 568, 20, 216}}
	if testing.Short() {
		sizes = [][4]int{{390, 844, 47, 336}, {320, 568, 20, 216}}
	}
	for _, sz := range sizes {
		bottom := float32(sz[3])
		for _, tc := range cases {
			a, m := newApp(t, tc.path, true)
			m.SetSecretary(true)
			tt := window(t, a.PhoneView(tc.path), float32(sz[0]), float32(sz[1]))
			tt.SetInsets(float32(sz[2]), 0, bottom, 0)
			frames(tt, 3)
			if tc.open != nil {
				tc.open(t, tt)
				frames(tt, 3)
			}
			for _, f := range tc.last {
				n, ok := tt.AccessByRole(f.role, f.name)
				if !ok {
					t.Fatalf("%s %v: no %q in %q", tc.name, sz, f.name, tt.Texts())
				}
				b := n.Bounds
				if end := b.Y + b.H; end > float32(sz[1])-bottom {
					t.Errorf("%s %v, bottom inset %v: %q ends at %v, under the inset (from %v)", tc.name, sz, bottom, f.name, end, float32(sz[1])-bottom)
				}
				if b.X < 0 || b.X+b.W > float32(sz[0]) {
					t.Errorf("%s %v: %q is wider than the window: %v", tc.name, sz, f.name, b)
				}
			}
		}
	}
}
