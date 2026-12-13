package client

import "testing"

// 矛盾 9, decided 2026-12-12: a waiting sub-agent stays out of EndedSubs;
// every other one not running goes there, as before (idle included).
func TestSubEnded(t *testing.T) {
	for raw, want := range map[string]bool{
		"completed": true, "done": true, "finished": true, "failed": true, "error": true, "stopped": true, "exited": true,
		"idle": true, "waiting": false, "running": false, "in_progress": false, "pending": false, "": false,
	} {
		if got := subEnded(raw); got != want {
			t.Errorf("subEnded(%q) = %v, want %v", raw, got, want)
		}
	}
}
