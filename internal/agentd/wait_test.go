package agentd

import (
	"testing"
	"time"
)

// Helpers the tests of every system use (not in the unix-only
// term_test.go, or the package's tests do not build on Windows).

func waitStatus(t *testing.T, m *Manager, id, status string) Meta {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var meta Meta
	for time.Now().Before(deadline) {
		meta, _ = m.Session(id)
		if meta.Status == status {
			return meta
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("session %s: status %s, want %s", id, meta.Status, status)
	return meta
}

func lastSeq(t *testing.T, m *Manager, id string) int64 {
	evs, err := m.store.ReadEvents(id, 0)
	if err != nil || len(evs) == 0 {
		return 0
	}
	return evs[len(evs)-1].Seq
}
