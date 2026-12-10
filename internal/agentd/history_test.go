package agentd

import (
	"testing"
	"time"
)

func TestStatusHistoryBounded(t *testing.T) {
	var m Meta
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	m.markStatus(StatusRunning, t0)
	m.markStatus(StatusRunning, t0.Add(time.Second)) // the same: not marked again
	if len(m.History) != 1 {
		t.Fatalf("%+v", m.History)
	}
	for i := 0; i < 3*historyMax; i++ {
		s := StatusRunning
		if i%2 == 0 {
			s = StatusIdle
		}
		m.markStatus(s, t0.Add(time.Duration(i)*time.Minute))
	}
	if len(m.History) != historyMax {
		t.Fatalf("%d marks", len(m.History))
	}
	// Older than historyAge goes.
	m.markStatus(StatusWaiting, t0.Add(30*24*time.Hour))
	if len(m.History) != 1 || m.History[0].S != StatusWaiting {
		t.Fatalf("%+v", m.History)
	}
	// historySince keeps the status the session was in at since.
	h := []StatusMark{{t0, StatusRunning}, {t0.Add(time.Hour), StatusIdle}, {t0.Add(3 * time.Hour), StatusRunning}}
	if got := historySince(h, t0.Add(2*time.Hour), true); len(got) != 2 || got[0].S != StatusIdle {
		t.Fatalf("%+v", got)
	}
	if historySince(h, t0, false) != nil {
		t.Fatal("history sent without being asked")
	}
}
