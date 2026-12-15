package team

import (
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// A message stored for an idle agent (no nudge on the way) is handed
// over by the bus sweep as the store is written: its safety tick is an
// hour, only the change signal wakes it.
func TestSweepDeliversOnStoreWrite(t *testing.T) {
	old := sweepSafety
	sweepSafety = time.Hour
	t.Cleanup(func() { sweepSafety = old })
	e := newEnv(t)
	w := e.worker(t)
	if _, err := e.h.db.Send(store.BusMessage{From: store.ToHuman, To: w.ID, Kind: "message", Text: "sweep me"}, []string{w.ID}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the message handed over", 5*time.Second, func() bool {
		for _, ev := range e.h.ReadLog(w.ID) {
			if ev.Kind == agentd.EventPrompt && strings.Contains(string(ev.Data), "sweep me") {
				return true
			}
		}
		return false
	})
}

// With no program running, the idle stop's loop looks twice and parks:
// no timer, until a session starts.
func TestReclaimParksWithNoProgram(t *testing.T) {
	old := reclaimEvery
	reclaimEvery = 20 * time.Millisecond
	t.Cleanup(func() { reclaimEvery = old })
	e := newEnv(t)
	waitFor(t, "two looks", 5*time.Second, func() bool { return e.h.reclaimLooks.Load() >= 2 })
	time.Sleep(300 * time.Millisecond) // 15 ticks, were it ticking
	if n := e.h.reclaimLooks.Load(); n != 2 {
		t.Fatalf("%d looks with no program running", n)
	}
	e.worker(t)
	waitFor(t, "looks again with a program running", 5*time.Second, func() bool { return e.h.reclaimLooks.Load() > 2 })
}
