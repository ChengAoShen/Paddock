package pool

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// A rest's end and a told reset are wall-clock times: one with a
// monotonic reading would be compared on a clock that stops in sleep.
func TestRestEndsOnTheWallClock(t *testing.T) {
	var s State
	s.Fail(FailRate, time.Time{})
	if strings.Contains(s.RestUntil().String(), "m=") {
		t.Fatalf("rest end carries a monotonic reading: %v", s.RestUntil())
	}
	h := http.Header{}
	h.Set("Retry-After", "120")
	if _, reset := Classify(429, h, nil); reset.IsZero() || strings.Contains(reset.String(), "m=") {
		t.Fatalf("reset %v", reset)
	}
}
