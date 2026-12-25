package board

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The timeline opens at 自动 with no range to choose first; the range
// buttons are in the board's toolbar (not the zoom bar), and a jump
// changes the range and fits it again.
func TestTimelineRangeInToolbar(t *testing.T) {
	a, _, tt := boardAppAt(t, "zh", "/board?view=timeline", 1440)
	ts := stateOf(a).tl
	if ts.rng.Peek() != "" {
		t.Fatalf("opens at %q, want 自动", ts.rng.Peek())
	}
	for _, r := range tlRanges() {
		if _, ok := tt.Find(rangeWord(r)); !ok {
			t.Errorf("no %q in the toolbar: %q", rangeWord(r), tt.Texts())
		}
	}
	bar, _ := tt.Find(nui.T("Board"))
	if rb, ok := tt.Find(nui.T("Time range")); !ok || rb.Y > bar.Y+bar.H {
		t.Errorf("the range is not in the toolbar: %v in %v", rb, bar)
	}
	for range 6 {
		tt.Pinch(ui.Point{X: 700, Y: 400}, 1.3)
	}
	if ts.ppm.Peek() == 0 || ts.scroll.X() == 0 {
		t.Fatalf("a pinch: ppm %v, scroll %v", ts.ppm.Peek(), ts.scroll.X())
	}
	nuitest.Click(t, tt, nui.T("Today"))
	if ts.rng.Peek() != "today" || ts.ppm.Peek() != 0 || ts.scroll.X() != 0 {
		t.Errorf("today: rng %q ppm %v scroll %v", ts.rng.Peek(), ts.ppm.Peek(), ts.scroll.X())
	}
	// At 1000 wide, in Chinese, the jumps are still buttons (the filters
	// fold into ⋯ first).
	_, _, nt := boardAppAt(t, "zh", "/board?view=timeline", 1000)
	if _, ok := nt.Find(nui.T("This week")); !ok {
		t.Errorf("no range buttons at 1000: %q", nt.Texts())
	}
}

// Zooming keeps the time under the pointer; a refresh keeps the zoom and
// the place.
func TestTimelineZoomKeepsTheTime(t *testing.T) {
	a, _, tt := boardAppAt(t, "en", "/board?view=timeline", 1440)
	ts := stateOf(a).tl
	nuitest.Click(t, tt, "This week")
	at := ui.Point{X: 760, Y: 400}
	for range 5 {
		tt.Pinch(at, 1.3)
	}
	x, k := ts.scroll.X(), ts.ppm.Peek()
	if k == 0 || x == 0 {
		t.Fatalf("ppm %v, scroll %v", k, x)
	}
	a.Refresh()
	nuitest.Settle(tt)
	if ts.ppm.Peek() != k || ts.scroll.X() != x {
		t.Errorf("a refresh: ppm %v → %v, scroll %v → %v", k, ts.ppm.Peek(), x, ts.scroll.X())
	}
	for range 5 {
		tt.Pinch(at, 1/1.3)
	}
	if ts.ppm.Peek() > k/3 && ts.ppm.Peek() != 0 {
		t.Errorf("zoomed back out: ppm %v", ts.ppm.Peek())
	}
}

// 自动 starts at the earliest work or wait in view, a week back at most,
// a quarter of an hour at least.
func TestTimelineAutoRange(t *testing.T) {
	now := time.Date(2026, 12, 12, 9, 30, 20, 0, time.Local)
	busy := client.Agent{ID: "a", Status: client.StatusIdle, Timeline: []client.Span{{Start: now.Add(-3 * time.Hour), Kind: "think"}}}
	from := tlRange("", []client.Agent{busy}, now)
	if from.After(now.Add(-15*time.Minute)) || from.Before(now.Add(-7*24*time.Hour)) {
		t.Errorf("auto from %v", from)
	}
	if got := tlRange("", nil, now); now.Sub(got) < 15*time.Minute {
		t.Errorf("nothing in view: %v", now.Sub(got))
	}
	if got := tlRange("2h", nil, now); got != now.Add(-2*time.Hour) {
		t.Errorf("2h: %v", got)
	}
}
