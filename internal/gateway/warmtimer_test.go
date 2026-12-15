package gateway

import (
	"testing"
	"time"

	"paddock/internal/config"
)

// The warm-up timer is armed for the next configured time (at most an
// hour ahead), soon while a time is due, and not at all without times:
// no minute ticker.
func TestUntilWarm(t *testing.T) {
	g := &Gateway{cfg: &config.Config{}}
	if d := g.untilWarm(time.Now(), time.Minute); d < 24*time.Hour {
		t.Fatalf("no warm-up configured: %v", d)
	}
	g.cfg.Warmup = &config.Warmup{Times: []string{"07:00", "13:30"}, Zone: "UTC"}
	day := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		now  time.Time
		want time.Duration
	}{
		{day.Add(6*time.Hour + 30*time.Minute), 30 * time.Minute},  // before 07:00
		{day.Add(3 * time.Hour), warmCap},                          // far before: capped
		{day.Add(7*time.Hour + 10*time.Minute), time.Minute},       // 07:00 due: soon
		{day.Add(13*time.Hour + 10*time.Minute), 20 * time.Minute}, // 07:00 past its slack, 13:30 next
		{day.Add(23*time.Hour + 30*time.Minute), warmCap},          // tomorrow's 07:00: capped
		{day.Add(6*time.Hour + 59*time.Minute + 30*time.Second), 30 * time.Second},
	} {
		if got := g.untilWarm(c.now, time.Minute); got != c.want {
			t.Errorf("at %s: %v, want %v", c.now.Format("15:04:05"), got, c.want)
		}
	}
}
