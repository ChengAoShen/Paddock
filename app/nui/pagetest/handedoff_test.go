//go:build !js

package pagetest

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// After a hand-off the board's columns show the conversation that goes
// on, once: the one handed off is its history, not a card beside it, and
// not counted as a conversation or as needing the person.
func TestHandedOffIsNoConversationOfItsOwn(t *testing.T) {
	a, _, nid := handedOffApp(t, "/board?view=columns")
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	if tt.HasText("Resume") || tt.HasText("Handed off to Claude Code") {
		t.Errorf("the handed-off conversation has a card: %q", tt.Texts())
	}
	if !tt.HasText("Document the pool's quota windows") {
		t.Fatalf("the conversation that took over has no card: %q", tt.Texts())
	}
	w := a.Workspace()
	for _, it := range a.Inbox() {
		if it.SessionID == "a-docs" {
			t.Errorf("the handed-off conversation is in the inbox: %+v", it)
		}
	}
	rows := client.RowsFromWorkspace(w, client.ConvFilter{}, "")
	if slices.ContainsFunc(rows, func(r client.ConversationRow) bool { return r.ID == "a-docs" }) ||
		!slices.ContainsFunc(rows, func(r client.ConversationRow) bool { return r.ID == nid }) {
		t.Errorf("conversation rows: %v", rowIDs(rows))
	}
	if len(rows) != len(w.Agents)-1 {
		t.Errorf("%d rows for %d sessions, one of them history", len(rows), len(w.Agents))
	}
}

func rowIDs(rows []client.ConversationRow) []string {
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids
}
