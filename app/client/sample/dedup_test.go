package sample

import (
	"testing"
)

// Every list that offers programs (New team, the composer, Defaults, the
// add-agent sheet) reads Workspace.Programs: one row per id, one per name.
func TestMockProgramsUnique(t *testing.T) {
	w, err := New(false).Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for _, p := range w.Programs {
		if ids[p.ID] || names[p.Name] {
			t.Errorf("%s (%s) is listed twice", p.ID, p.Name)
		}
		ids[p.ID], names[p.Name] = true, true
	}
}
