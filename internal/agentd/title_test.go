package agentd

import (
	"context"
	"testing"

	"paddock/internal/acp"
)

// A team agent's title is made from its task, not Paddock's brief before
// it, and a note of Paddock's makes none.
func TestPromptTitle(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"Fix the login bug\nmore", "Fix the login bug"},
		{"You are \"后端\" (worker) on a Paddock agent team; \"lead\" gave you the task below. Paddock's tools are named...\n\n## Task\n\nAdd the /health endpoint\nwith a test", "Add the /health endpoint"},
		{"[Paddock team bus] You have a new message.\n\n--- report from w ---\nReport (done): ok", ""},
		{"You are right, go on", "You are right, go on"},
	} {
		if got := PromptTitle(c.text); got != c.want {
			t.Errorf("PromptTitle(%.30q) = %q, want %q", c.text, got, c.want)
		}
	}
}

// A title given to a session (a team agent named after its task, or one
// the person typed) stays when the agent proposes its own; a session
// without one takes the agent's.
func TestGivenTitleKept(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	given, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Title: "后端: Add the /health endpoint"})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	info := acp.SessionNotification{Update: acp.SessionUpdate{Kind: acp.UpdateSessionInfo, Title: "Paddock worker completion"}}
	m.get(given.ID).SessionUpdate(info)
	m.get(plain.ID).SessionUpdate(info)
	if meta, _ := m.Session(given.ID); meta.Title != "后端: Add the /health endpoint" {
		t.Errorf("given title replaced: %q", meta.Title)
	}
	if meta, _ := m.Session(plain.ID); meta.Title != "Paddock worker completion" {
		t.Errorf("the agent's title not taken: %q", meta.Title)
	}
	// Renamed by the person: kept from then on.
	if _, err := m.SetTitle(ctx, plain.ID, "Mine"); err != nil {
		t.Fatal(err)
	}
	m.get(plain.ID).SessionUpdate(info)
	if meta, _ := m.Session(plain.ID); meta.Title != "Mine" {
		t.Errorf("renamed title replaced: %q", meta.Title)
	}
}
