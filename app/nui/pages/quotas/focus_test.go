package quotas

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

func accountApp(t *testing.T, start string) (*nui.App, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })

	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 520)
	for i := 0; i < 6; i++ {
		tt.Frame()
	}
	return a, tt
}

// cardLooks is the pixels of the rectangle r, summed per channel.
func cardLooks(tt *ui.Tester, r ui.Rect) (sum [3]uint64) {
	img := tt.Image()
	for y := int(r.Y) - 4; y < int(r.Y+r.H)+4; y++ {
		for x := int(r.X) - 4; x < int(r.X+r.W)+4; x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			sum[0], sum[1], sum[2] = sum[0]+uint64(cr), sum[1]+uint64(cg), sum[2]+uint64(cb)
		}
	}
	return
}

// The card is outlined for a moment, then it looks as the others do.
func TestQuotasAccountHighlight(t *testing.T) {
	// The moment is ended by the test, not by a clock a loaded machine
	// can run past before the first look.
	var end func()
	highlightTimer = func(d time.Duration, f func()) *time.Timer {
		if d != highlightFor {
			t.Errorf("the mark lasts %v, not %v", d, highlightFor)
		}
		end = f
		return time.NewTimer(time.Hour)
	}
	t.Cleanup(func() { highlightTimer = time.AfterFunc })
	_, marked := accountApp(t, "/quotas?account=ollama/local")
	r, ok := marked.Find("Ollama")
	if !ok {
		t.Fatal("no card")
	}
	// the card's whole box, not its label
	box := ui.Rect{X: r.X - 30, Y: r.Y - 40, W: r.W + 260, H: 300}
	before := cardLooks(marked, box)
	if end == nil {
		t.Fatal("the mark has no end")
	}
	end()
	for i := 0; i < 40; i++ {
		marked.Frame()
	}
	if after := cardLooks(marked, box); after == before {
		t.Fatal("the card is still marked after its moment")
	}
}

// The flow links to /quotas?account=<id>: the page scrolls to that
// account's card (below the fold otherwise).
func TestQuotasAccountFocus(t *testing.T) {
	_, plain := accountApp(t, "/quotas")
	r0, ok := plain.Find("Ollama")
	if ok && r0.Y+r0.H <= 520 {
		t.Fatalf("the card is in view without the link (%v): the test shows nothing", r0)
	}
	_, tt := accountApp(t, "/quotas?account=ollama/local")
	r, ok := tt.Find("Ollama")
	if !ok || r.Y < 0 || r.Y+r.H > 520 {
		t.Fatalf("the card is not scrolled into view: %v %v", r, ok)
	}
}
