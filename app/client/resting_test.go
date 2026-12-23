package client

import (
	"testing"
	"time"
)

// An agent whose program stopped with nothing under way rests (idle); one
// cut off in a turn is stopped. Being put to sleep is nothing new to read.
func TestRestingAndTurnOver(t *testing.T) {
	t0 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	hist := func(ss ...Status) (h []StatusMark) {
		for i, s := range ss {
			h = append(h, StatusMark{T: t0.Add(time.Duration(i) * time.Minute), S: s})
		}
		return h
	}
	for name, c := range map[string]struct {
		st     Status
		reason string
		h      []StatusMark
		want   bool
	}{
		"slept":           {StatusStopped, "idle", nil, true},
		"stopped idle":    {StatusStopped, "", hist(StatusRunning, StatusIdle, StatusStopped), true},
		"cut off":         {StatusStopped, "", hist(StatusIdle, StatusRunning, StatusStopped), false},
		"while asking":    {StatusStopped, "", hist(StatusRunning, StatusWaiting, StatusStopped), false},
		"not known":       {StatusStopped, "", nil, false},
		"running, not it": {StatusRunning, "idle", nil, false},
	} {
		if got := restingStop(c.st, c.reason, c.h); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	a := Agent{Updated: t0.Add(time.Hour), History: hist(StatusIdle, StatusRunning, StatusIdle, StatusStopped)}
	if got := TurnOver(a); !got.Equal(t0.Add(2 * time.Minute)) {
		t.Errorf("turn over at %v", got)
	}
	if got := TurnOver(Agent{Updated: t0}); !got.Equal(t0) {
		t.Errorf("no history: %v", got)
	}
}
