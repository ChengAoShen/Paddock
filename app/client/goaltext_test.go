package client

import "testing"

// The program's echo of a goal Paddock set is told apart from the reply,
// and the verdict line is left out of what the page shows.
func TestGoalReply(t *testing.T) {
	note := "(Paddock: when the goal is fully met and checked, end your final reply with a line that says only GOAL DONE. If it cannot be met without the person, end it instead with a line \"GOAL BLOCKED: <why>\"; that line also ends the goal.)"
	for _, tc := range []struct{ in, echo, reply string }{
		{"Goal set: create done.txt " + note, "create done.txt", ""},
		{"Goal set: create done.txt\n\n" + note + "\n\nAfter you say GOAL DONE, Paddock runs `test -f done.txt` in this folder: the goal is met only when it exits 0.Goal: create done.txt", "create done.txt", ""},
		{"Goal set: x " + note + "\n\nI'll start with the tests.", "x", "I'll start with the tests."},
		{"Created done.txt with ok.\n\nGOAL DONE", "", "Created done.txt with ok."},
		{"notes/missing.txt does not exist.\n**GOAL BLOCKED: the file is missing**\n", "", "notes/missing.txt does not exist."},
		{"GOAL DONE", "", ""},
		{"The GOAL DONE line is how I say it.", "", "The GOAL DONE line is how I say it."},
	} {
		echo, reply := GoalReply(tc.in)
		if echo != tc.echo || reply != tc.reply {
			t.Errorf("%q: echo %q reply %q, want %q %q", tc.in, echo, reply, tc.echo, tc.reply)
		}
	}
}
