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
		setWay(&d, "claude", way)
		if got := wayOf(d, "claude"); got != way || d.Model != "m" {
			t.Errorf("%s: read back %s (%+v)", way, got, d)
		}
	}
	d := client.AgentDefault{Direct: true, Switch: true}
	setWay(&d, "claude", wayPool)
	if d.Direct || d.Switch {
		t.Fatalf("pool kept %+v", d)
	}
	// An agent with no accounts to switch is plain direct.
	if got := wayOf(client.AgentDefault{Direct: true, Switch: true}, "opencode"); got != wayDirect {
		t.Fatalf("opencode: %s", got)
	}
}

// Leaving the pool, a default model of the pool's becomes the program's
// own name for it, or its own default; and the picker then offers only
// the program's own models, back to all with the pool.
func TestDirectDefaultModel(t *testing.T) {
	for _, c := range [][3]string{
		{"claude", "claude/claude-opus-5-5", "claude-opus-5-5"},
		{"claude", "group/coding", ""},
		{"codex", "codex/gpt-6-luna", "gpt-6-luna"},
		{"opencode", "anthropic/claude-x", "anthropic/claude-x"},
	} {
		d := client.AgentDefault{Model: c[1]}
		setWay(&d, c[0], wayDirect)
		if d.Model != c[2] || !d.Direct {
			t.Errorf("%s %s: %+v, want %q", c[0], c[1], d, c[2])
		}
	}
	w := &client.Workspace{
		Programs: []client.Program{{ID: "claude", Icon: "claudecode", Reported: &client.AgentReported{Models: []client.ModelOption{{Value: "opus"}}}}},
		Models:   []client.ModelInfo{{ID: "group/coding", Group: true}, {ID: "deepseek/deepseek-v4"}},
	}
	ids := func(ms []client.ModelInfo) (out []string) {
		for _, m := range ms {
			out = append(out, m.ID)
		}
		return out
	}
	if got := ids(defaultModels(w, "claude", client.AgentDefault{Direct: true})); len(got) != 1 || got[0] != "opus" {
		t.Errorf("direct offers %v", got)
	}
	if got := ids(defaultModels(w, "claude", client.AgentDefault{})); len(got) != 3 {
		t.Errorf("pool offers %v", got)
	}
}
