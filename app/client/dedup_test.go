package client

import "testing"

// An older node lists Antigravity CLI under two ids: one program, one row.
func TestDedupProgramsMergesAgy(t *testing.T) {
	ins, installed := dedupPrograms([]NodeAgent{
		{ID: "antigravity", Name: "Antigravity CLI", Installed: true},
		{ID: "claude", Name: "Claude Code", Installed: true, Version: "2"},
		{ID: "agy", Name: "Antigravity CLI", Installed: true, Version: "1.5.25"},
	})
	if len(ins) != 2 || len(installed) != 2 {
		t.Fatalf("want 2 programs, got %+v %v", ins, installed)
	}
	if ins[0].ID != "antigravity" || ins[0].Version != "1.5.25" {
		t.Errorf("merged: %+v", ins[0])
	}
}
