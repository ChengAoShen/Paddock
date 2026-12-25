package quotas

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) {
	nui.SyncReads = true
	os.Exit(hometest.Run(m))
}

func accountApp(t *testing.T, start string) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, sample.New(false), "en", start)
	return a, nuitest.Window(t, a.View, 1440, 520)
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
	_, tt := accountApp(t, "/quotas?account=ollama/local")
	r, ok := tt.Find("Ollama")
	if !ok {
		t.Fatal("no card")
	}
	box := ui.Rect{X: r.X - 60, Y: r.Y - 14, W: 30, H: 60} // the card's left edge
	before := cardLooks(tt, box)
	tt.Advance(highlightFor + 500*time.Millisecond)
	nuitest.Settle(tt)
	if after := cardLooks(tt, box); after == before {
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
