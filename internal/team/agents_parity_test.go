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

// side.go:123 liveStatus (the same set as agentd isLive,
// session_lifecycle.go:128) against agents.Alive.
func TestParitySideLive(t *testing.T) {
	// 矛盾 1/10: "", unknown and terminal are idle (alive) in agents, not live here.
	known := map[string]bool{"": true, "odd": true, "terminal": true}
	for _, raw := range rawStatuses {
		want := liveStatus(raw)
		got := agents.Alive(agents.StateOf(agents.Signals{Process: raw}))
		if got != want && !known[raw] {
			t.Errorf("liveStatus(%q) = %v, agents.Alive = %v", raw, want, got)
		}
	}
}

// secretary.go:384 live: everything but stopped, exited, error and "".
func TestParitySecretaryLive(t *testing.T) {
	// 矛盾 12: live() calls handed_off live; agents says stopped. "" is idle in
	// agents (矛盾 1) but not live here.
	known := map[string]bool{"": true, "handed_off": true}
	for _, raw := range rawStatuses {
		want := live(raw)
		got := agents.Alive(agents.StateOf(agents.Signals{Process: raw}))
		if got != want && !known[raw] {
			t.Errorf("live(%q) = %v, agents.Alive = %v", raw, want, got)
		}
	}
}
