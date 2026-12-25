package devices

import (
	"strings"
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// A machine card's conversation count shows whole: "2 conversations
// running", never "2 conversati…".
func TestMachineCountWhole(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/devices")
	tt := nuitest.Window(t, a.View, 1100, 1600)
	n := 0
	for _, x := range tt.AccessAll() {
		if !strings.HasSuffix(x.Name, " conversations running") && !strings.HasSuffix(x.Name, " conversation running") {
			continue
		}
		n++
		r, ok := tt.Find(x.Name)
		if !ok || x.Bounds.W+0.5 < r.W || x.Bounds.W < 80 {
			t.Errorf("%q shows %v wide (its words %v)", x.Name, x.Bounds.W, r.W)
		}
	}
	if n == 0 {
		t.Fatalf("no count on the machine cards: %q", tt.Texts())
	}
}
