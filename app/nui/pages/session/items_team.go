package session

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"paddock/app/client"
	"paddock/app/nui"
)

// briefRe is what Paddock's team layer puts before a team agent's task
// (internal/team: leadPrompt, workerPrompt), up to the task itself.
var briefRe = regexp.MustCompile(`(?s)^You are "[^"\n]*".*?\n\n## Task\n\n`)

// teamBrief splits a team agent's first message into Paddock's
// instructions and the task the person (or the lead) gave.
func teamBrief(text string) (brief, task string, ok bool) {
	m := briefRe.FindString(text)
	if m == "" {
		return "", text, false
	}
	return strings.TrimSpace(strings.TrimSuffix(m, "## Task\n\n")), strings.TrimSpace(text[len(m):]), true
}

// sysRe is what begins a message Paddock itself gave the agent: "[Paddock
// merge]", "[Paddock team bus]", "[Paddock]".
var sysRe = regexp.MustCompile(`^\[Paddock(?: ([a-z][a-z ]*?))?\]\s*`)

// sysLabel says what Paddock itself told the agent.
var sysLabel = map[string]string{
	"merge": "Paddock asked the agent to merge the lines' branches", "rejoin": "Lines joined back: their digest",
	"split": "Paddock: a split line's context", "fork": "Paddock: this branch's context", "handoff": "Paddock: the work handed over",
	"rewind":         "Paddock: the conversation was rewound",
	"brief":          "Paddock: what newly needs you", // to the secretary (internal/team secretary.go)
	"settings":       "Settings changed",              // to the secretary: what it may do now
	"team":           "Paddock: the team changed",     // attach.go: moved under a lead, or out
	"side question":  "Paddock: a side question",
	"advisor":        "Advisor's review",     // a held review that came late (internal/team advisor.go)
	"advisor answer": "The advisor's answer", // to the person's question
	"consult":        "A consultation",       // in the advisor's own conversation
	// Since 0.0.7 Paddock's notes are of five kinds (client.ReadPaddockNote).
	"review": "Paddock: the advisor", // a consultation, its answer, a review
	"goal":   "Goal",
}

// reviewByRe is a review's findings sent back to its author (internal/team
// review.go SendBack): "Findings of <reviewer>'s review of <what>:".
var reviewByRe = regexp.MustCompile(`^Findings of (.+?)'s review of `)

// fromRunRe is what a rule (or a workflow) tells an agent (internal/workflow
// runners.go marker): `From the rule "<name>" (<run> · <step>)`.
var fromRunRe = regexp.MustCompile(`^From the (rule|workflow) ("(?:[^"\\]|\\.)*")`)

// noteFrom labels a note by who it is from when the note says: the
// reviewer of a review sent back ("Review by 主控"), the rule that sent a
// message ("Rule · w8 接力"); "" for others (sysLabel's words).
func noteFrom(n client.PaddockNote) string {
	switch n.Kind {
	case client.MarkReview:
		if m := reviewByRe.FindStringSubmatch(n.Body); m != nil {
			who := m[1]
			if strings.EqualFold(who, "lead") {
				who = nui.T("Lead")
			}
			return nui.T("Review by {0}", who)
		}
	case client.MarkBrief:
		if m := fromRunRe.FindStringSubmatch(n.Body); m != nil {
			name, err := strconv.Unquote(m[2])
			if err != nil {
				name = strings.Trim(m[2], `"`)
			}
			if m[1] == "rule" {
				return nui.T("Rule · {0}", name)
			}
			return nui.T("Workflow") + " · " + name
		}
	}
	return ""
}

var sysIcon = map[string]string{"merge": "rejoin", "rejoin": "rejoin", "split": "split", "fork": "fork", "team bus": "bubble", "team": "people"}

// busMsgRe is one message of a team-bus delivery (internal/team bus.go
// render): "--- report from 后端 ---", "--- message from you (to everyone) ---",
// "--- message from 修复登录·alice (another team) ---".
// With several senders each names whom to answer: ` (reply to: "…")`.
var busMsgRe = regexp.MustCompile(`(?m)^--- (\w+) from (.+?)( \(another team\))?( \(to everyone\))?(?: \(reply to: "[^"\n]*"\))? ---\n`)

// replyHintRe is the line that tells the agent how to answer: for the
// agent, not the person.
var replyHintRe = regexp.MustCompile(`(?m)^Reply with the paddock send_message tool.*$\n?`)

// busReportRe is a report's first line: "Report (done): …".
var busReportRe = regexp.MustCompile(`^Report \((\w+)\)`)

// busMsg is one message of a team-bus delivery.
type busMsg struct {
	kind, from, text string
	other            bool // from an agent of another team
}

// busMessages reads a team-bus delivery's messages (body: after the
// "[Paddock team bus]" line).
func busMessages(body string) []busMsg {
	locs := busMsgRe.FindAllStringSubmatchIndex(body, -1)
	var out []busMsg
	for i, l := range locs {
		end := len(body)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		text := body[l[1]:end]
		text = replyHintRe.ReplaceAllString(text, "")
		out = append(out, busMsg{kind: body[l[2]:l[3]], from: body[l[4]:l[5]], text: strings.TrimSpace(text), other: l[6] >= 0})
	}
	return out
}

// busLabel is the folded line of a team-bus delivery: who wrote, and for
// a report how it stands.
func busLabel(msgs []busMsg) string {
	if len(msgs) == 0 {
		return nui.T("Paddock: team messages")
	}
	whoOf := func(n string) string {
		if n == "you" {
			return nui.T("you")
		}
		if strings.EqualFold(n, "lead") {
			return nui.T("Lead")
		}
		return n
	}
	who := func(m busMsg) string {
		if m.other {
			return nui.T("{0} (another team)", whoOf(m.from))
		}
		return whoOf(m.from)
	}
	if len(msgs) > 1 {
		var names []string
		for _, m := range msgs {
			if n := who(m); !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
		return nui.T("{0} messages from {1}", len(msgs), strings.Join(names, ", "))
	}
	m := msgs[0]
	switch m.kind {
	case "report":
		st := "done"
		if r := busReportRe.FindStringSubmatch(m.text); r != nil {
			st = r[1]
		}
		word := map[string]string{"done": nui.T("done (report)"), "failed": nui.T("failed (report)"), "working": nui.T("working (report)"),
			"blocked": nui.T("blocked (report)")}[st]
		if word == "" {
			word = st
		}
		return nui.T("{0} reported: {1}", who(m), strings.TrimSuffix(word, " (report)"))
	case "task":
		return nui.T("Task from {0}", who(m))
	case "question":
		return nui.T("Question from {0}", who(m))
	case "share":
		return nui.T("{0} shared something", who(m))
	}
	return nui.T("Message from {0}", who(m))
}

// fromPerson: every message of the delivery is the person's own (an
// "@name" message on the team): it shows as theirs.
func fromPerson(msgs []busMsg) bool {
	for _, m := range msgs {
		if m.from != "you" {
			return false
		}
	}
	return len(msgs) > 0
}
