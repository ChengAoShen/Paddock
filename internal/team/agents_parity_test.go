package team

import (
	"testing"

	"paddock/internal/agents"
)

// The Hub's status helpers against internal/agents (B1). Only reads; B2
// replaces them with agents and deletes this file. Known differences are
// numbered as in docs/DESIGN-代码结构.md 矛盾清单.

var rawStatuses = []string{"starting", "running", "waiting", "idle", "stopped", "exited", "error", "terminal", "handed_off", "", "odd"}

// ingest.go:594 settledStatus
func TestParitySettledStatus(t *testing.T) {
	subs := []string{"", "running", "done", "error", "stopped"}
	for _, prev := range subs {
		for _, next := range subs {
			want := settledStatus(prev, next)
			got := agents.Settled(agents.State(prev), agents.State(next))
			if string(got) != want {
				t.Errorf("settledStatus(%q, %q) = %q, agents.Settled = %q", prev, next, want, got)
			}
		}
	}
}

// legacySideLive is side.go:123 liveStatus (the same set as agentd isLive,
// session_lifecycle.go:128) as it was before B2.
func legacySideLive(s string) bool {
	switch s {
	case "starting", "idle", "running", "waiting":
		return true
	}
	return false
}

// legacySecretaryLive is secretary.go:384 live() as it was before B2.
func legacySecretaryLive(s string) bool {
	switch s {
	case "stopped", "exited", "error", "":
		return false
	}
	return true
}

// B2 replaced both with agents.ProcessAlive (矛盾 12).
func TestParityProcessAlive(t *testing.T) {
	for _, raw := range rawStatuses {
		got := agents.ProcessAlive(raw)
		// side/agentd: terminal is now alive (its program runs).
		if want := legacySideLive(raw); got != want && raw != "terminal" {
			t.Errorf("side liveStatus(%q) = %v, agents.ProcessAlive = %v", raw, want, got)
		}
		// secretary: handed_off and unknown strings are no longer alive.
		if want := legacySecretaryLive(raw); got != want && raw != "handed_off" && raw != "odd" {
			t.Errorf("secretary live(%q) = %v, agents.ProcessAlive = %v", raw, want, got)
		}
	}
}
