package agentd

import "testing"

func TestSwitchAccounts(t *testing.T) {
	m := newManager(t)
	on := true
	s, err := m.SetUpSwitch("claude", "direct", "", &on)
	if err != nil || !s.Switch || !s.Switchable || s.Mode != "direct" {
		t.Fatalf("setup %+v %v", s, err)
	}
	if k := m.switchKind("claude", ""); k != "claude" {
		t.Fatalf("own model: kind %q", k)
	}
	if k := m.switchKind("claude", "claude-opus-5-5"); k != "claude" {
		t.Fatalf("bare model: kind %q", k)
	}
	if k := m.switchKind("claude", "group/coding"); k != "" {
		t.Fatalf("a pool ref is not held to one kind: %q", k)
	}
	// Back to the pool clears Switch.
	if s, _ := m.SetUp("claude", "pool", "group/coding"); s.Switch {
		t.Fatal("pool mode kept switch")
	}
	if k := m.switchKind("claude", ""); k != "" {
		t.Fatalf("pool mode: kind %q", k)
	}
	if _, err := m.SetUpSwitch("fake", "direct", "", &on); err != nil {
		t.Fatal(err)
	}
	if k := m.switchKind("fake", ""); k != "" {
		t.Fatalf("an agent without subscriptions to switch: %q", k)
	}

	if g := gatewayFor("http://gw", Meta{Gateway: true, Only: "codex"}); g != "http://gw/only/codex" {
		t.Fatal(g)
	}
	if g := gatewayFor("http://gw", Meta{Gateway: false, Only: "codex"}); g != "" {
		t.Fatal(g)
	}
}
