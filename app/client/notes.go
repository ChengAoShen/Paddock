package client

import (
	"regexp"
	"strings"
)

// A note is what Paddock itself told an agent, as a message of the
// conversation: "[Paddock team] You have a new message." Its mark says
// which of five kinds it is (internal/team, internal/agentd goal.go).
const (
	MarkTeam    = "team"    // the team changed, team messages, merge and split
	MarkHandoff = "handoff" // context from other work: handoff, fork, rewind, side question, rejoin
	MarkReview  = "review"  // the advisor: a consultation, its answer, its review
	MarkGoal    = "goal"    // a round of Paddock's goal
	MarkBrief   = "brief"   // to the secretary: what needs the person, its settings
)

// PaddockNote is a message Paddock itself gave the agent.
type PaddockNote struct {
	// Kind is a Mark* kind, "" for a mark not known (a bare "[Paddock]").
	Kind string
	// Mark is the mark's words as written: the kind, or before 0.0.7 one
	// of the old marks ("team bus", "fork", "advisor answer"…).
	Mark string
	// Body is the text after the mark.
	Body string
	// Messages: the body is a delivery of team messages ("--- message
	// from X ---" each), read with the bus format.
	Messages bool
}

// The mark is a kind's words, or (before 0.0.7) a workflow run's
// "[Paddock workflow <run> · <step> <n>]".
var paddockNoteRe = regexp.MustCompile(`^\[Paddock(?: ([a-z][a-z ]*?)| (workflow) [^\]\n]*)?\]\s*`)

// oldMarks are the marks before 0.0.7, by the kind each became.
var oldMarks = map[string]string{
	"team bus": MarkTeam, "merge": MarkTeam,
	"fork": MarkHandoff, "rewind": MarkHandoff, "split": MarkHandoff, "rejoin": MarkHandoff, "side question": MarkHandoff,
	"advisor": MarkReview, "advisor answer": MarkReview, "consult": MarkReview,
	"settings": MarkBrief, "workflow": MarkBrief,
}

// ReadPaddockNote reads a message as a note of Paddock's; ok is false for
// anything else (the person's own words).
func ReadPaddockNote(text string) (n PaddockNote, ok bool) {
	m := paddockNoteRe.FindStringSubmatch(text)
	if m == nil {
		return PaddockNote{}, false
	}
	n = PaddockNote{Mark: m[1] + m[2], Body: text[len(m[0]):]}
	switch n.Mark {
	case MarkTeam, MarkHandoff, MarkReview, MarkGoal, MarkBrief:
		n.Kind = n.Mark
	default:
		n.Kind = oldMarks[n.Mark]
	}
	n.Messages = n.Mark == "team bus" || n.Kind == MarkTeam && strings.HasPrefix(n.Body, "You have ") && strings.Contains(n.Body, "\n--- ")
	return n, true
}
