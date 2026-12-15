// Package hubtext holds the words the Hub writes into conversations and
// team messages that the App reads back: a goal's note and verdict lines
// (internal/agentd goal.go) and a report's head, marks and branch line
// (internal/team). The Hub writes with them and the App
// (app/client goaltext.go, busword.go) reads with them, so there is one
// copy. It imports no paddock package: both sides use it.
package hubtext

import (
	"regexp"
	"strings"
)

// A goal run by the program itself (Claude Code's /goal) is set with
// GoalNote after the objective; the agent ends its last reply with its
// verdict, GoalDone or GoalBlocked and why.
const (
	GoalDone    = "GOAL DONE"
	GoalBlocked = "GOAL BLOCKED"

	// GoalNoteStart and GoalNoteEnd begin and end GoalNote.
	GoalNoteStart = "(Paddock: when the goal is fully met"
	GoalNoteEnd   = "that line also ends the goal.)"

	// GoalNote goes after a program's objective. The program's goal
	// machinery takes it as part of the goal: Claude Code's checker model
	// judges the objective as its condition, so the note says the blocked
	// line ends the goal too. It is one line that begins with neither
	// verdict, so the program's echo of the objective ("Goal set: …") is
	// never read as one.
	GoalNote = GoalNoteStart + " and checked, end your final reply with a line that says only " + GoalDone +
		". If it cannot be met without the person, end it instead with a line \"" + GoalBlocked + ": <why>\"; " + GoalNoteEnd

	// GoalCheckHead and GoalCheckEnd begin and end GoalCheck's line.
	GoalCheckHead = "After you say " + GoalDone + ", Paddock runs `"
	GoalCheckEnd  = "the goal is met only when it exits 0."
)

// GoalCheck is the line that tells the agent the goal's check command.
func GoalCheck(command string) string {
	return GoalCheckHead + command + "` in this folder: " + GoalCheckEnd
}

// ReportHead begins a report's message: "Report (done): ".
func ReportHead(status string) string { return "Report (" + status + "): " }

var reportHeadRe = regexp.MustCompile(`^Report \((\w+)\): `)

// ReportStatus is the status a report's message begins with (ReportHead)
// and the rest of it; ok is false for any other text.
func ReportStatus(text string) (status, rest string, ok bool) {
	m := reportHeadRe.FindStringSubmatch(text)
	if m == nil {
		return "", text, false
	}
	return m[1], text[len(m[0]):], true
}

// The marks a report made over a reviewer's objection carries, in
// parentheses on a line of its own.
const (
	OverruledAdvisor  = "reported over the advisor's objection"
	OverruledReviewer = "reported over the reviewer's objection"
)

// BranchLine is the line a report ends with when its agent works on a
// branch of its own.
func BranchLine(branch, worktree string) string {
	return "(branch " + branch + ", worktree " + worktree + ")"
}

// BranchLineRe finds BranchLine in a message: branch and worktree are its
// two groups.
var BranchLineRe = regexp.MustCompile(`(?m)^\(branch (\S+), worktree (.+)\)$`)

// IsReportOf: text is a report with one of statuses.
func IsReportOf(text string, statuses ...string) bool {
	for _, s := range statuses {
		if strings.HasPrefix(text, ReportHead(s)) {
			return true
		}
	}
	return false
}
