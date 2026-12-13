package client

import (
	"testing"

	"paddock/internal/agents"
)

// The App's status mappers against internal/agents (B1). Only reads; B3
// replaces the mappers with agents and deletes this file. Known
// differences are listed with their number in docs/DESIGN-代码结构.md
// 矛盾清单.

// asState is today's client.Status in agents' words.
func asState(s Status) agents.State {
	switch s {
	case StatusWaiting:
		return agents.NeedsYou
	case StatusStarting, StatusRunning, StatusIdle, StatusDone, StatusError, StatusStopped:
		return agents.State(s)
	}
	return "?" + agents.State(s)
}

var rawStatuses = []string{"starting", "running", "waiting", "idle", "stopped", "exited", "error", "terminal", "", "stuck"}

func TestParityMapStatus(t *testing.T) {
	// 矛盾 1: mapStatus passes "", unknown and terminal through; agents reads them as idle.
	known := map[string]bool{"": true, "stuck": true, "terminal": true}
	for _, raw := range rawStatuses {
		for _, o := range []*Outage{nil, {Kind: "quota"}, {Kind: "quota", Running: true}} {
			st := mapStatus(raw)
			if o != nil {
				st = outageStatus(st, o)
			}
			got := agents.StateOf(agents.Signals{Process: raw, Outage: o != nil, OutageRunning: o != nil && o.Running})
			if want := asState(st); got != want && !known[raw] {
				t.Errorf("mapStatus(%q) outage %+v = %s, agents.StateOf = %s", raw, o, want, got)
			}
		}
	}
}

// A live member with approvals waits. Ended members discard stale items.
func TestParityApprovals(t *testing.T) {
	for _, raw := range rawStatuses {
		want := agents.NeedsYou
		switch raw {
		case agents.ProcStopped, agents.ProcExited, agents.ProcHandedOff:
			want = agents.Stopped
		case agents.ProcError:
			want = agents.Error
		}
		if got := agents.StateOf(agents.Signals{Process: raw, Approvals: 1}); got != want {
			t.Errorf("%q with an approval = %s, want %s", raw, got, want)
		}
	}
}

func TestParityMapSubStatus(t *testing.T) {
	// 矛盾 1: mapSubStatus passes unknown values through; agents reads them as idle.
	for _, raw := range []string{"completed", "done", "finished", "failed", "error", "", "in_progress", "pending", "running", "idle", "stopped", "waiting"} {
		want := asState(mapSubStatus(raw))
		if got := agents.StateOf(agents.Signals{Sub: true, SubStatus: raw}); got != want {
			t.Errorf("mapSubStatus(%q) = %s, agents.StateOf = %s", raw, want, got)
		}
	}
}

func TestParityRunStatus(t *testing.T) {
	for _, raw := range []string{"running", "waiting", "paused", "failed", "done", "stopped", "", "odd"} {
		if want, got := asState(runStatus(raw)), agents.RunState(raw); got != want {
			t.Errorf("runStatus(%q) = %s, agents.RunState = %s", raw, want, got)
		}
	}
}

// summary.go:315 stateOf: the time spans' words from agents' predicates.
func TestParityStateOf(t *testing.T) {
	for _, s := range []Status{StatusStarting, StatusRunning, StatusWaiting, StatusIdle, StatusDone, StatusError, StatusStopped} {
		a := asState(s)
		var got string
		switch {
		case agents.Busy(a):
			got = "working"
		case a == agents.NeedsYou:
			got = "waiting"
		case a == agents.Idle || a == agents.Done:
			got = "idle"
		default:
			got = "asleep"
		}
		if want := stateOf(s); got != want {
			t.Errorf("stateOf(%s) = %s, from agents %s", s, want, got)
		}
	}
}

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
