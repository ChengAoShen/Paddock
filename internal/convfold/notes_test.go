package convfold

import "testing"

// agentd's notice that the agent could not be put on the session's model
// is a warning line naming the model asked for and the one it runs.
func TestFoldModelRefused(t *testing.T) {
	f := newFolder()
	f.event("notice", map[string]any{"message": "Codex could not be set to gpt-9; it is running on GPT-6.2 Sol",
		"model": map[string]string{"agent": "Codex", "asked": "gpt-9", "actual": "GPT-6.2 Sol"}})
	f.event("notice", map[string]any{"message": "something else"})
	if len(f.c.items) != 2 {
		t.Fatalf("%d items", len(f.c.items))
	}
	n := f.c.items[0].Note
	if n == nil || n.Kind != "model_refused" || n.Severity != "warning" || n.Agent != "Codex" || n.Title != "gpt-9" || n.Detail != "GPT-6.2 Sol" {
		t.Fatalf("note %+v", n)
	}
	if f.c.items[1].Note != nil || f.c.items[1].Text != "something else" {
		t.Fatalf("plain notice %+v", f.c.items[1])
	}
}

// A notice that names a note of Paddock's own (the team's tools given to
// a program started again for them) is a quiet info line.
func TestFoldPaddockNote(t *testing.T) {
	f := newFolder()
	f.event("notice", map[string]any{"message": "Team tools connected", "note": "team_tools"})
	if len(f.c.items) != 1 {
		t.Fatalf("%d items", len(f.c.items))
	}
	if n := f.c.items[0].Note; n == nil || n.Kind != "team_tools" || n.Severity != "info" || n.Title != "Team tools connected" {
		t.Fatalf("note %+v", n)
	}
}
