package client

import (
	"testing"
	"time"
)

// State spans come from the status history: working, waiting for the
// person, idle, nothing while stopped; joined, clipped to the range.
func TestStateSpans(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
	a := Agent{Status: StatusRunning, Step: "Run go test ./...", History: []StatusMark{
		{at(0), StatusStarting}, {at(1), StatusRunning}, {at(10), StatusWaiting}, {at(15), StatusRunning},
		{at(30), StatusIdle}, {at(40), StatusStopped}, {at(50), StatusRunning},
	}}
	got := StateSpans(a, at(5), at(60))
	want := []struct {
		st         string
		start, end int
	}{{StateWorking, 5, 10}, {StateWaiting, 10, 15}, {StateWorking, 15, 30}, {StateIdle, 30, 40}, {StateAsleep, 40, 50}, {StateWorking, 50, 60}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, w := range want {
		if got[i].State != w.st || !got[i].Start.Equal(at(w.start)) || !got[i].End.Equal(at(w.end)) {
			t.Fatalf("span %d: %+v, want %+v", i, got[i], w)
		}
	}
	if got[len(got)-1].Label != "Run go test ./..." {
		t.Fatalf("current span's label %q", got[len(got)-1].Label)
	}
}
