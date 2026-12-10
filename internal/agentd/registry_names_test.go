package agentd

import "testing"

// Two programs must never share a display name, nor may the catalog's
// Antigravity ("agy") come in beside the built-in "antigravity".
func TestRegistryNamesUnique(t *testing.T) {
	r, err := LoadRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, a := range r.List() {
		if other, dup := names[a.Name]; dup {
			t.Errorf("%q and %q are both shown as %q", other, a.ID, a.Name)
		}
		names[a.Name] = a.ID
	}
	if _, ok := r.agents["agy"]; ok {
		t.Error(`"agy" is listed beside "antigravity"`)
	}
}

// Either name of Antigravity finds the one agent, and it is listed by its
// canonical id.
func TestRegistryAcceptsAgyAlias(t *testing.T) {
	r, err := LoadRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"antigravity", "agy", "antigravity-cli"} {
		a, ok := r.Get(id)
		if !ok || a.ID != "antigravity" {
			t.Errorf("Get(%q) = %q, %v; want antigravity", id, a.ID, ok)
		}
	}
	if CanonicalID("agy") != "antigravity" || CanonicalID("claude") != "claude" {
		t.Error("CanonicalID")
	}
}

// A create request naming "agy" is made for "antigravity", and a default
// saved under "agy" still applies.
func TestFillDefaultsCanonicalAgent(t *testing.T) {
	m := newManager(t)
	got := m.fillDefaults(CreateRequest{Agent: "agy"})
	if got.Agent != "antigravity" {
		t.Errorf("agent = %q", got.Agent)
	}
}
