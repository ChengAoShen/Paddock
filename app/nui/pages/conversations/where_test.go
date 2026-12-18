package conversations

import (
	"testing"

	"paddock/app/client"
)

// An origin that names how a conversation began, not the one it was forked
// from, is no place: a real list read "分叉自 handoff".
func TestWhereOriginKind(t *testing.T) {
	w := &client.Workspace{Agents: []client.Agent{{ID: "a1", Name: "lead", TaskID: "t1"}, {ID: "a2", Name: "calc", ParentID: "a1", Origin: "delegate"}},
		Tasks: []client.Task{{ID: "t1", Title: "walk team"}}}
	if got := where(client.ConversationRow{ID: "a2", ParentID: "a1", Origin: "delegate"}, w); got != "Under walk team" {
		t.Errorf("delegate: %q", got)
	}
	if got := where(client.ConversationRow{ID: "a3", Origin: "a1"}, w); got != "Forked from walk team" {
		t.Errorf("fork: %q", got)
	}
	// under the task the row names beside it: not said again
	if got := where(client.ConversationRow{ID: "a2", ParentID: "a1", Title: "walk team"}, w); got != "" {
		t.Errorf("under its own task: %q", got)
	}
}
