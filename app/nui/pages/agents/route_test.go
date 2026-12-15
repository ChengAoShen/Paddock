package agents

import (
	"testing"

	"paddock/app/client"
)

// The two ways round-trip through the defaults; Switch is cleared (not
// used since 0.0.22); Claude Code with nothing set goes by model (direct).
func TestWays(t *testing.T) {
	for _, way := range []string{wayPool, wayDirect} {
		d := client.AgentDefault{Direct: true, Switch: true, Model: "m"}
		setWay(&d, "claude", way)
		if got := wayOf(d, "claude"); got != way || d.Model != "m" || d.Switch {
			t.Errorf("%s: read back %s (%+v)", way, got, d)
		}
	}
	d := client.AgentDefault{Direct: true, Switch: true}
	setWay(&d, "claude", wayPool)
	if d.Direct || d.Switch || !d.Pool {
		t.Fatalf("pool kept %+v", d)
	}
	if got := wayOf(client.AgentDefault{}, "claude"); got != wayDirect {
		t.Fatalf("claude by default: %s", got)
	}
	if got := wayOf(client.AgentDefault{}, "opencode"); got != wayPool {
		t.Fatalf("opencode by default: %s", got)
	}
	if got := wayOf(client.AgentDefault{Direct: true, Switch: true}, "opencode"); got != wayDirect {
		t.Fatalf("opencode: %s", got)
	}
}

// Leaving the pool, a program whose way the model decides keeps its model
// (another vendor's goes through the gateway); any other's default model
// of the pool's becomes its own name for it. The picker of one whose way
// the model decides offers every model; any other's, direct, only its own.
func TestDirectDefaultModel(t *testing.T) {
	for _, c := range [][3]string{
		{"claude", "claude/claude-opus-5-5", "claude/claude-opus-5-5"},
		{"claude", "group/coding", "group/coding"},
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
	if got := ids(defaultModels(w, "claude", client.AgentDefault{Direct: true})); len(got) != 3 {
		t.Errorf("claude, by model, offers %v", got)
	}
	if got := ids(defaultModels(w, "claude", client.AgentDefault{Pool: true})); len(got) != 3 {
		t.Errorf("pool offers %v", got)
	}
}
