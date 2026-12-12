package board

import (
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// The timeline opens at 自动 with no range to choose first; the range
// buttons are in the board's toolbar (not the zoom bar), and a jump
// changes the range and fits it again.
func TestTimelineRangeInToolbar(t *testing.T) {
	a, _, tt := boardAppAt(t, "zh", "/board?view=timeline", 1440)
	ts := &pageStateOf(a).st.tl
	if ts.rng != "" {
		t.Fatalf("opens at %q, want 自动", ts.rng)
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
	ts.ppm, ts.scroll.X = 1, 40 // zoomed and scrolled
	if err := tt.Click(nui.T("Today")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ts.rng != "today" || ts.ppm != 0 || ts.scroll.X != 0 {
		t.Errorf("today: rng %q ppm %v scroll %v", ts.rng, ts.ppm, ts.scroll.X)
	}
	// At 1000 wide, in Chinese, the jumps are still buttons (the filters
	// fold into ⋯ first).
	_, _, nt := boardAppAt(t, "zh", "/board?view=timeline", 1000)
	if _, ok := nt.Find(nui.T("This week")); !ok {
		t.Errorf("no range buttons at 1000: %q", nt.Texts())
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
