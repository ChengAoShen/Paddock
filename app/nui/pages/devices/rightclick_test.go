package devices

import (
	"testing"

	"paddock/app/client/sample"
)

// A paired device's row gives its "⋯" menu on a right click too.
func TestPairedRowRightClick(t *testing.T) {
	_, tt := pairApp(t, joinedSample{hubSample{Mock: sample.New(false)}})
	if err := tt.RightClick("iPhone"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	found := false
	for _, s := range tt.Menu() {
		if s == "Revoke…" {
			found = true
		}
	}
	if !found {
		t.Fatalf("right-click menu %q, want Revoke…", tt.Menu())
	}
}
