package client

import (
	"strings"

	"paddock/internal/hubtext"
)

// A goal run by the program itself (Claude Code's /goal) is set with
// Paddock's note after the objective (hubtext.GoalNote): the
// program says the whole of it back as a reply ("Goal set: … (Paddock:
// when the goal is fully met …)"), and the agent ends its last reply with
// its verdict, "GOAL DONE" or "GOAL BLOCKED: why". Both are Paddock's
// machinery, not the agent's answer: the page leaves the echo out (the
// goal's prompt is the round's quiet line) and the verdict too (the goal's
// strip shows the state).

// The note's and the check line's ends, as the Hub writes them.
const (
	goalNoteStart = hubtext.GoalNoteStart
	goalNoteEnd   = hubtext.GoalNoteEnd
	goalCheckHead = hubtext.GoalCheckHead
	goalCheckEnd  = hubtext.GoalCheckEnd
)

// GoalReply splits an agent's message into the program's echo of a goal
// Paddock set (echo, its words before Paddock's note: "Goal set: …"; ""
// when the message is none) and the reply the page shows, without the
// verdict line it may end with.
func GoalReply(text string) (echo, reply string) {
	reply = text
	if i := strings.Index(text, goalNoteStart); i >= 0 {
		echo = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text[:i]), "Goal set:"))
		if echo == "" {
			echo = "…"
		}
		rest := text[i:]
		if j := strings.Index(rest, goalNoteEnd); j >= 0 {
			rest = rest[j+len(goalNoteEnd):]
		} else {
			rest = "" // the note is all there is so far (streaming)
		}
		rest = strings.TrimSpace(rest)
		if strings.HasPrefix(rest, goalCheckHead) {
			if j := strings.Index(rest, goalCheckEnd); j >= 0 {
				rest = strings.TrimSpace(rest[j+len(goalCheckEnd):])
			} else {
				rest = ""
			}
		}
		// The program's own restating of the objective, glued on.
		if strings.HasPrefix(rest, "Goal:") {
			if j := strings.IndexByte(rest, '\n'); j >= 0 {
				rest = strings.TrimSpace(rest[j+1:])
			} else {
				rest = ""
			}
		}
		reply = rest
	}
	return echo, withoutVerdict(reply)
}

// withoutVerdict drops the last line when it is a goal verdict.
func withoutVerdict(s string) string {
	t := strings.TrimRight(s, " \t\r\n")
	i := strings.LastIndexByte(t, '\n')
	last := strings.TrimSpace(t[i+1:])
	last = strings.Trim(last, "*`_ ") // the agent may set it in bold or code
	if last == hubtext.GoalDone || last == hubtext.GoalBlocked || strings.HasPrefix(last, hubtext.GoalBlocked+":") {
		return strings.TrimRight(t[:max(i, 0)], " \t\r\n")
	}
	return s
}
