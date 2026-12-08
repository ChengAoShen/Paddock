package agentd

import (
	"context"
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

func TestSwitchAccounts(t *testing.T) {
	m := newManager(t)
	on := true
	s, err := m.SetUpSwitch("claude", "direct", "", &on)
	if err != nil || !s.Switch || !s.Switchable || s.Mode != "direct" {
		t.Fatalf("setup %+v %v", s, err)
	}
	fill := func(agent, model string) string {
		return route(m.fillDefaults(CreateRequest{Agent: agent, Model: model}))
	}
	if r := fill("claude", ""); r != "only:claude" {
		t.Fatalf("own model: %s", r)
	}
	if r := fill("claude", "claude-opus-5-5"); r != "only:claude" {
		t.Fatalf("bare model: %s", r)
	}
	// A pool model picked for an agent whose default is direct goes
	// through the pool, as the pickers that offer it say.
	if r := fill("claude", "group/coding"); r != "pool" {
		t.Fatalf("a pool ref: %s", r)
	}
	// Back to the pool clears Switch.
	if s, _ := m.SetUp("claude", "pool", "group/coding"); s.Switch {
		t.Fatal("pool mode kept switch")
	}
	if r := fill("claude", ""); r != "pool" {
		t.Fatalf("pool mode: %s", r)
	}
	if _, err := m.SetUpSwitch("fake", "direct", "", &on); err != nil {
		t.Fatal(err)
	}
	if r := fill("fake", ""); r != "direct" {
		t.Fatalf("an agent without subscriptions to switch: %s", r)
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
		{Meta{Gateway: true, Only: "claude"}, CreateRequest{Agent: "claude"}, "only:claude", "switch"},
		{Meta{Gateway: true, Only: "claude"}, CreateRequest{Agent: "codex"}, "only:codex", "switch, to another vendor's agent"},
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
