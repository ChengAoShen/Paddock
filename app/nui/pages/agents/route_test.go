package agents

import (
	"testing"

	"paddock/app/client"
)

// The two ways round-trip through the defaults; Switch is cleared (not
// used since 0.0.22); Claude Code is on the pool whatever its defaults say
// (0.0.23).
func TestWays(t *testing.T) {
	for _, way := range []string{wayPool, wayDirect} {
		d := client.AgentDefault{Direct: true, Switch: true, Model: "m"}
		setWay(&d, "opencode", way)
		if got := wayOf(d, "opencode"); got != way || d.Switch {
			t.Errorf("%s: read back %s (%+v)", way, got, d)
		}
	}
	d := client.AgentDefault{Direct: true, Switch: true}
	setWay(&d, "claude", wayPool)
	if d.Direct || d.Switch || !d.Pool {
		t.Fatalf("pool kept %+v", d)
	}
	for _, d := range []client.AgentDefault{{}, {Direct: true}} {
		if got := wayOf(d, "claude"); got != wayPool {
			t.Fatalf("claude %+v: %s", d, got)
		}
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

// The panel shows the program the address names (?program=), else the
// first one listed; a phone opens a program's own page only when named.
func TestSelected(t *testing.T) {
	progs := sorted([]client.Program{{ID: "qwen"}, {ID: "codex", Installed: true}, {ID: "claude", Installed: true}})
	if progs[0].ID != "claude" || progs[2].ID != "qwen" {
		t.Fatalf("order %+v", progs)
	}
	for _, c := range []struct {
		id, want string
		named    bool
	}{
		{"", "claude", false},
		{"qwen", "qwen", true},
		{"nosuch", "claude", false},
	} {
		if got, named := selected(c.id, progs); got.ID != c.want || named != c.named {
			t.Errorf("%q: %s %v", c.id, got.ID, named)
		}
	}
}
