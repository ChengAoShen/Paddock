package client

import "testing"

// Paddock's notes read as their kind, the marks before 0.0.7 too; the
// person's own words are not notes.
func TestReadPaddockNote(t *testing.T) {
	for _, c := range []struct {
		text, kind, mark string
		messages         bool
	}{
		{"[Paddock team] You have a new message.\n\n--- report from 后端 ---\nReport (done): ok", MarkTeam, "team", true},
		{"[Paddock team] You have 2 new messages.\n\n--- message from lead ---\nhi", MarkTeam, "team", true},
		{"[Paddock team] The person moved you into a Paddock agent team", MarkTeam, "team", false},
		{"[Paddock handoff] This conversation is a branch of an earlier one", MarkHandoff, "handoff", false},
		{"[Paddock review] Held: the advisor asked for changes", MarkReview, "review", false},
		{"[Paddock goal] Round 2: carry on toward the goal", MarkGoal, "goal", false},
		{"[Paddock brief] New since the last brief:\n- x", MarkBrief, "brief", false},
		// Before 0.0.7.
		{"[Paddock team bus] You have a new message.\n\n--- message from you ---\nhi", MarkTeam, "team bus", true},
		{"[Paddock merge] Merge the work of these branches", MarkTeam, "merge", false},
		{"[Paddock fork] This conversation is a branch", MarkHandoff, "fork", false},
		{"[Paddock rewind] The person rewound", MarkHandoff, "rewind", false},
		{"[Paddock split] This conversation is one line", MarkHandoff, "split", false},
		{"[Paddock rejoin] These lines were brought back", MarkHandoff, "rejoin", false},
		{"[Paddock side question] The person is asking", MarkHandoff, "side question", false},
		{"[Paddock advisor] Held", MarkReview, "advisor", false},
		{"[Paddock advisor answer] The advisor's answer", MarkReview, "advisor answer", false},
		{"[Paddock consult] c-1 — lead asks", MarkReview, "consult", false},
		{"[Paddock settings] The person changed your settings.", MarkBrief, "settings", false},
		{"[Paddock] Parts of this work were split off", "", "", false},
		{"[Paddock] The person denied your request (x). Their reason: no", "", "", false},
		{"[Paddock workflow run_0a1b2c3d4e5f · stage 2]\nPipeline stage 2 of 3: build.", MarkBrief, "workflow", false},
		// Since 0.0.7: a run's brief and a denial.
		{"[Paddock brief] From the rule \"CI\" (run_0a1b2c3d4e5f · task 1):\n\nfix it", MarkBrief, "brief", false},
		{"[Paddock brief] The person denied your request (x). Their reason: no", MarkBrief, "brief", false},
	} {
		n, ok := ReadPaddockNote(c.text)
		if !ok || n.Kind != c.kind || n.Mark != c.mark || n.Messages != c.messages || n.Body == "" || n.Body[0] == ' ' {
			t.Errorf("%q: %+v %v", c.text, n, ok)
		}
	}
	for _, s := range []string{"fix the [Paddock team] bug", "[paddock team] x", "Hello"} {
		if _, ok := ReadPaddockNote(s); ok {
			t.Errorf("%q read as a note", s)
		}
	}
}
