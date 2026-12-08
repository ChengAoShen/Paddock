package agents

import (
	"testing"

	"paddock/app/client"
)

// The three ways round-trip through the defaults, and the quota pool
// clears Switch as well as Direct.
func TestWays(t *testing.T) {
	for _, way := range []string{wayPool, wayOnly, wayDirect} {
		d := client.AgentDefault{Direct: true, Switch: true, Model: "m"}
		setWay(&d, way)
		if got := wayOf(d, "claude"); got != way || d.Model != "m" {
			t.Errorf("%s: read back %s (%+v)", way, got, d)
		}
	}
	d := client.AgentDefault{Direct: true, Switch: true}
	setWay(&d, wayPool)
	if d.Direct || d.Switch {
		t.Fatalf("pool kept %+v", d)
	}
	// An agent with no accounts to switch is plain direct.
	if got := wayOf(client.AgentDefault{Direct: true, Switch: true}, "opencode"); got != wayDirect {
		t.Fatalf("opencode: %s", got)
	}
}
