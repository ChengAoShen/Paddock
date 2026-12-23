package client

import (
	"strings"
	"testing"
	"time"
)

// A difficulty-routed group sends a title (light) to one account and the
// work (standard) to another: that is its tiers, not "Switched account";
// a switch within a tier still says so.
func TestSwitchesAcrossTiers(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	routes := []gwRoute{ // newest first
		{Time: at(5), Session: "s1", Provider: "claude", Account: "b@x", Status: 200, Tier: "standard", Why: "used_up", SwitchedFrom: "a@x"},
		{Time: at(4), Session: "s1", Provider: "codex", Account: "t@x", Status: 200, Tier: "light", Why: "order"},
		{Time: at(3), Session: "s1", Provider: "claude", Account: "a@x", Status: 200, Tier: "standard", Why: "order"},
		{Time: at(2), Session: "s1", Provider: "codex", Account: "t@x", Status: 200, Tier: "light", Why: "order"},
	}
	items := []Item{{ID: "i1", Kind: "user", Time: at(0)}}
	_, out := accountSwitches(routes, "s1", items)
	var notes []string
	for _, it := range out {
		if it.Kind == "notice" {
			notes = append(notes, it.Text)
		}
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "claude · a@x → claude · b@x") {
		t.Fatalf("notices %q", notes)
	}
}
