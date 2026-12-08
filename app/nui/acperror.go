package nui

import (
	"regexp"
	"strconv"
	"strings"
)

// acpErrRe is an agent's protocol error as Paddock words it
// ("acp error -32002: Resource not found (…)"), to the end of the text.
var acpErrRe = regexp.MustCompile(`acp error (-?\d+): (?s:.*)$`)

// acpErrText are the common JSON-RPC and ACP error codes in plain words.
var acpErrText = map[int]string{
	-32700: "The agent could not read Paddock's request.",
	-32600: "The agent could not read Paddock's request.",
	-32601: "The agent does not support this.",
	-32602: "The agent did not accept what it was asked.",
	-32603: "The agent ran into an error of its own.",
	-32800: "Cancelled.",
	-32000: "The agent needs you to sign in.",
	-32002: "The agent could not find it (it may have been removed).",
}

// PlainError words an agent's protocol error for people: the text with
// its "acp error <code>: …" in plain words (in the views' language), and
// the raw text for a tooltip; raw is "" when there was none to word.
func PlainError(s string) (plain, raw string) {
	loc := acpErrRe.FindStringSubmatchIndex(s)
	if loc == nil {
		return s, ""
	}
	code, _ := strconv.Atoi(s[loc[2]:loc[3]])
	words, ok := acpErrText[code]
	if !ok {
		return s, ""
	}
	before := strings.TrimSpace(s[:loc[0]])
	if before == "" {
		return T(words), s
	}
	return AgentdText(strings.TrimSuffix(before, ":")) + ": " + T(words), s
}
