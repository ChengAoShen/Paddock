package devices

import (
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// A paired device's row gives its "⋯" menu on a right click too.
func TestPairedRowRightClick(t *testing.T) {
	_, tt := pairApp(t, joinedSample{hubSample{Mock: sample.New(false)}})
	if err := tt.RightClick("iPhone"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Revoke…")
}

// Where a device was paired from is the tip of its name, right by it.
func TestPairedFromTip(t *testing.T) {
	_, tt := pairApp(t, joinedSample{hubSample{Mock: sample.New(false)}})
	nuitest.TipBeside(t, tt, "iPhone", "Paired from MacBook Air")
}
