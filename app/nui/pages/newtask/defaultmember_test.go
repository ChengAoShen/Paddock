package newtask

import (
	"testing"

	"paddock/app/client"
)

// With no program given, a new agent (the board's New conversation, a
// draft) gets the program the start page picks first, Claude Code when it
// is installed, not whichever the Hub lists first.
func TestDefaultMemberPrefersStartPagePick(t *testing.T) {
	w := &client.Workspace{Programs: []client.Program{
		{ID: "antigravity", Name: "Antigravity CLI", Installed: true},
		{ID: "claude", Name: "Claude Code", Installed: true},
		{ID: "codex", Name: "Codex", Installed: true},
	}}
	if got := DefaultMember(w, "").Program; got != "claude" {
		t.Fatalf("DefaultMember(\"\") program = %q, want claude", got)
	}
	if got := DefaultMember(w, "codex").Program; got != "codex" {
		t.Fatalf("DefaultMember(codex) program = %q, want codex", got)
	}
	if got := DefaultMember(w, "nope").Program; got != "claude" {
		t.Fatalf("DefaultMember(nope) program = %q, want claude", got)
	}
}
