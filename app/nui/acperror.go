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

// PlainError words an error for people: an agent's protocol error with
// its "acp error <code>: …" in plain words, a raw Go, ssh, http or vendor
// error as one plain sentence (errplain.go), in the views' language; and
// the raw text for a tooltip or the log. raw is "" when there was none to
// word.
func PlainError(s string) (plain, raw string) {
	for _, r := range poolRules {
		if r.re.MatchString(s) {
			p, _ := plainRaw(s)
			return p, s
		}
	}
	loc := acpErrRe.FindStringSubmatchIndex(s)
	if loc == nil {
		if p, ok := plainRaw(s); ok {
			return p, s
		}
		return s, ""
	}
	code, _ := strconv.Atoi(s[loc[2]:loc[3]])
	words, ok := acpErrText[code]
	if !ok {
		if p, ok := plainRaw(s); ok {
			return p, s
		}
		return s, ""
	}
	before := strings.TrimSpace(s[:loc[0]])
	if before == "" {
		return T(words), s
	}
	return AgentdText(strings.TrimSuffix(before, ":")) + ": " + T(words), s
}
