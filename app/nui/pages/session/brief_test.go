package session

import "testing"

func TestTeamBrief(t *testing.T) {
	brief, task, ok := teamBrief("You are \"lead\", the lead of a Paddock agent team.\nUse the tools.\n\n## Task\n\nDraw the picture\n\n## Task\n\nkept")
	if !ok || task != "Draw the picture\n\n## Task\n\nkept" || brief != "You are \"lead\", the lead of a Paddock agent team.\nUse the tools." {
		t.Fatalf("brief %q task %q ok %v", brief, task, ok)
	}
	if _, task, ok := teamBrief("You are right.\n\n## Task\n\nx"); ok || task == "x" {
		t.Fatal("a person's own message was split")
	}
}
