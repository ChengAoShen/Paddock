package nui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// At a phone's width a sheet's foot stays above what the system draws over
// the window's bottom (the tab bar, the home indicator): its button ends
// above the bottom inset.
func TestPhoneSheetAboveTabBar(t *testing.T) {
	SetLang("en")
	open := true
	tt := ui.NewTester(func(c *ui.Context) {
		SheetDialog(c, &open, "Add", 520, func() {
			ui.Text(c, "Body")
		}, func() {
			Btn(c, "Go on", "", BtnPrimary, BtnMd)
		})
	}, 402, 874)
	tt.SetInsets(62, 0, 83, 0)
	tt.Frame()
	tt.Frame()
	b, ok := tt.AccessByRole(ui.RoleButton, "Go on")
	if !ok {
		t.Fatalf("no button in %q", tt.Texts())
	}
	if bottom := b.Bounds.Y + b.Bounds.H; bottom > 874-83 {
		t.Errorf("the sheet's button ends at %v, under the bottom inset (from %v)", bottom, 874-83)
	}
}
