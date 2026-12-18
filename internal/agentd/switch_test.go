package agentd

import (
	"os"
	"path/filepath"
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

// Claude Code and Codex always go through the pool (0.0.23), whatever the
// model, unless held to their vendor's accounts (Only); a Direct in the
// request or the defaults is read and dropped. Any other program goes
// direct unless set up on the pool or given a model only the pool has.
func TestLaunchWiredAlwaysPool(t *testing.T) {
	m := newManager(t)
	fill := func(agent, model string) string {
		return route(m.fillDefaults(CreateRequest{Agent: agent, Model: model}))
	}
	for _, c := range []struct{ agent, model, want string }{
		{"claude", "", "pool"},
		{"claude", "claude-opus-5-5", "pool"},
		{"claude", "claude/claude-opus-5-5", "pool"},
		{"claude", "codex/gpt-6-sol", "pool"},
		{"claude", "group/coding", "pool"},
		{"codex", "", "pool"},
		{"codex", "claude/claude-opus-5-5", "pool"},
		{"fake", "", "direct"},
	} {
		if r := fill(c.agent, c.model); r != c.want {
			t.Errorf("%s on %q: %s, want %s", c.agent, c.model, r, c.want)
		}
	}
	if got := m.fillDefaults(CreateRequest{Agent: "claude", Model: "claude/claude-opus-5-5"}); got.Model != "claude/claude-opus-5-5" {
		t.Errorf("its own vendor's pool ref stays a pool ref: %q", got.Model)
	}
	// An older app's "direct" set-up changes no way for them.
	s, err := m.SetUp("claude", "direct", "")
	if err != nil || s.Switch || s.Mode != "pool" {
		t.Fatalf("setup %+v %v", s, err)
	}
	if d, _ := m.Defaults(); d["claude"].Direct {
		t.Errorf("direct saved: %+v", d["claude"])
	}
	// A defaults.json of 0.0.22 saying direct is read and dropped.
	if err := os.WriteFile(filepath.Join(m.opts.Home, "defaults.json"), []byte(`{"claude":{"model":"claude-opus-5-5","direct":true},"fake":{"direct":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := fill("claude", ""); r != "pool" {
		t.Fatalf("old direct default: %s", r)
	}
	if r := fill("fake", ""); r != "direct" {
		t.Fatalf("another program's direct default: %s", r)
	}
	// A request that names its way keeps it, whatever the defaults say
	// (what a Hub settled is not decided again on a node), except Direct
	// for Claude Code and Codex.
	for _, c := range []struct {
		req  CreateRequest
		want string
	}{
		{CreateRequest{Agent: "fake", Pool: true}, "pool"},
		{CreateRequest{Agent: "claude", Only: "claude"}, "only:claude"},
		{CreateRequest{Agent: "claude", Direct: true}, "pool"},
		{CreateRequest{Agent: "codex", Direct: true}, "pool"},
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

// A session made from another one reaches its models the same way,
// unless it names another way or a model only the pool has; one of
// Claude Code or Codex goes through the pool, made from a direct one too.
func TestFollowRoute(t *testing.T) {
	for _, c := range []struct {
		from  Meta
		req   CreateRequest
		want  string
		label string
	}{
		{Meta{Gateway: true}, CreateRequest{Agent: "claude"}, "pool", "pool"},
		{Meta{}, CreateRequest{Agent: "claude"}, "pool", "a direct one"},
		{Meta{Gateway: true, Only: "claude"}, CreateRequest{Agent: "claude"}, "pool", "switch (before 0.0.22)"},
		{Meta{Gateway: true, Only: "claude"}, CreateRequest{Agent: "codex"}, "pool", "switch, to another vendor's agent"},
		{Meta{}, CreateRequest{Agent: "claude", Model: "claude/claude-opus-5-5"}, "pool", "its own vendor's pool model"},
		{Meta{}, CreateRequest{Agent: "claude", Direct: true}, "pool", "an older request's direct"},
		{Meta{Gateway: true, Only: "claude"}, CreateRequest{Agent: "opencode"}, "direct", "switch, to an agent with no accounts to switch"},
		{Meta{}, CreateRequest{Agent: "opencode"}, "direct", "direct, another program"},
		{Meta{Gateway: true}, CreateRequest{Agent: "opencode"}, "pool", "pool, another program"},
		{Meta{}, CreateRequest{Agent: "opencode", Pool: true}, "pool", "another way chosen"},
	} {
		req := c.req
		req.FollowMeta(c.from)
		if r := route(req); r != c.want {
			t.Errorf("%s: %s, want %s", c.label, r, c.want)
		}
	}
}
