package agentd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// route is how a filled-in request reaches its models.
func route(r CreateRequest) string {
	switch {
	case r.Only != "":
		return "only:" + r.Only
	case r.Direct:
		return "direct"
	case r.Pool:
		return "pool"
	}
	return "undecided"
}

// The model decides the way (0.0.22): the program's own models go direct,
// another vendor's models and groups through the gateway; an agent set
// up on the pool keeps the pool; Switch is not used any more.
func TestModelDecidesTheWay(t *testing.T) {
	m := newManager(t)
	fill := func(agent, model string) string {
		return route(m.fillDefaults(CreateRequest{Agent: agent, Model: model}))
	}
	for _, c := range []struct{ agent, model, want string }{
		{"claude", "", "direct"},
		{"claude", "claude-opus-5-5", "direct"},
		{"claude", "claude/claude-opus-5-5", "direct"},
		{"claude", "codex/gpt-6-sol", "pool"},
		{"claude", "group/coding", "pool"},
		{"codex", "", "direct"},
		{"codex", "claude/claude-opus-5-5", "pool"},
		{"fake", "", "direct"},
	} {
		if r := fill(c.agent, c.model); r != c.want {
			t.Errorf("%s on %q: %s, want %s", c.agent, c.model, r, c.want)
		}
	}
	if got := m.fillDefaults(CreateRequest{Agent: "claude", Model: "claude/claude-opus-5-5"}); got.Model != "claude-opus-5-5" {
		t.Errorf("its own vendor's pool ref runs as its own model: %q", got.Model)
	}
	s, err := m.SetUp("claude", "direct", "")
	if err != nil || s.Switch || !s.Switchable || s.Mode != "direct" {
		t.Fatalf("setup %+v %v", s, err)
	}
	// Set up on the pool: kept so, for its own models too.
	if _, err := m.SetUp("claude", "pool", "group/coding"); err != nil {
		t.Fatal(err)
	}
	if r := fill("claude", ""); r != "pool" {
		t.Fatalf("pool mode: %s", r)
	}
	if r := fill("claude", "claude-opus-5-5"); r != "pool" {
		t.Fatalf("pool mode, own model: %s", r)
	}
	// A request that names its way keeps it, whatever the defaults say:
	// what a Hub settled is not decided again on a node.
	for _, c := range []struct {
		req  CreateRequest
		want string
	}{
		{CreateRequest{Agent: "fake", Pool: true}, "pool"},
		{CreateRequest{Agent: "claude", Only: "claude"}, "only:claude"},
		{CreateRequest{Agent: "claude", Direct: true}, "direct"},
		{CreateRequest{Agent: "claude", Direct: true, Only: "claude"}, "only:claude"},
	} {
		if r := route(m.fillDefaults(c.req)); r != c.want {
			t.Errorf("%+v: %s, want %s", c.req, r, c.want)
		}
	}

	if g := gatewayFor("http://gw", Meta{Gateway: true, Only: "codex"}); g != "http://gw/only/codex" {
		t.Fatal(g)
	}
	if g := gatewayFor("http://gw", Meta{Gateway: false, Only: "codex"}); g != "" {
		t.Fatal(g)
	}
}

// A default saved before 0.0.22 on its own vendor's pool model, not
// direct, was set up on the pool: it stays there.
func TestOldPoolDefaultKept(t *testing.T) {
	m := newManager(t)
	if err := os.WriteFile(filepath.Join(m.opts.Home, "defaults.json"), []byte(`{"claude":{"model":"claude/claude-opus-5-5"},"codex":{"effort":"high"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := route(m.fillDefaults(CreateRequest{Agent: "claude"})); r != "pool" {
		t.Fatalf("claude: %s", r)
	}
	if r := route(m.fillDefaults(CreateRequest{Agent: "codex"})); r != "direct" {
		t.Fatalf("codex: %s", r)
	}
}

// A session made from another one reaches its models the same way,
// unless it names another way or a model only the pool has.
func TestFollowRoute(t *testing.T) {
	for _, c := range []struct {
		from  Meta
		req   CreateRequest
		want  string
		label string
	}{
		{Meta{Gateway: true}, CreateRequest{Agent: "claude"}, "pool", "pool"},
		{Meta{}, CreateRequest{Agent: "claude"}, "direct", "direct"},
		{Meta{Gateway: true, Only: "claude"}, CreateRequest{Agent: "claude"}, "direct", "switch (before 0.0.22)"},
		{Meta{Gateway: true, Only: "claude"}, CreateRequest{Agent: "codex"}, "direct", "switch, to another vendor's agent"},
		{Meta{}, CreateRequest{Agent: "claude", Model: "claude/claude-opus-5-5"}, "direct", "its own vendor's pool model"},
		{Meta{Gateway: true, Only: "claude"}, CreateRequest{Agent: "opencode"}, "direct", "switch, to an agent with no accounts to switch"},
		{Meta{}, CreateRequest{Agent: "claude", Model: "group/coding"}, "pool", "a pool model chosen"},
		{Meta{}, CreateRequest{Agent: "claude", Pool: true}, "pool", "another way chosen"},
	} {
		req := c.req
		req.FollowMeta(c.from)
		if r := route(req); r != c.want {
			t.Errorf("%s: %s, want %s", c.label, r, c.want)
		}
	}
}

// A direct session cannot be given a model only the pool serves.
func TestDirectRefusesPoolModel(t *testing.T) {
	m := newManager(t)
	_, err := m.Create(context.Background(), CreateRequest{Agent: "claude", Dir: t.TempDir(), Direct: true, Model: "group/coding"})
	if err == nil || !strings.Contains(err.Error(), "quota pool") {
		t.Fatalf("err %v", err)
	}
}
