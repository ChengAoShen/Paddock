package devices

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// A machine card's conversation count shows whole: "2 conversations
// running", never "2 conversati…".
func TestMachineCountWhole(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/devices", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1100, 1600)
	for range 3 {
		tt.Frame()
	}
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
