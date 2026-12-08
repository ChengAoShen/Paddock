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
