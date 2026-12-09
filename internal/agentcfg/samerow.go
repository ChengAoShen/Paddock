package agentcfg

import (
	"regexp"
	"strings"
)

// Row is one of an agent's model rows: its value and the name it shows.
type Row struct{ Value, Name string }

// SameModelRow is the agent's own row, among rows, that is the very model
// ref names, one of the pool's Claude models (claude/claude-opus-5-5): a row
// whose value is that id (with or without a context hint such as [1m]), or
// an alias row whose name says the model and its version (Claude Code's
// opus row, named "Opus 5.5"). Claude Code switches to such a row itself,
// in place, and the gateway serves it from the pool as it does the ref: the
// two are one choice. Not the "default" row, which follows the account.
func SameModelRow(rows []Row, ref string) (string, bool) {
	// Claude Code's own name for the pool's model (OwnModel); then its row
	// by that id, or an alias row whose name says it.
	id := strings.ToLower(OwnModel("claude", ref))
	if id == "" || id == ref || !strings.Contains(ref, "/") {
		return "", false
	}
	byName := ""
	for _, r := range rows {
		if r.Value == "" || r.Value == "default" || strings.Contains(r.Value, "/") {
			continue
		}
		if strings.ToLower(r.Value) == id {
			return r.Value, true
		}
		if strings.ToLower(contextHint.ReplaceAllString(r.Value, "")) == id || modelIDOfName(r.Name) == id {
			if byName == "" {
				byName = r.Value
			}
		}
	}
	return byName, byName != ""
}

var (
	contextHint = regexp.MustCompile(`\[[0-9]+[mk]\]$`)
	// "Opus 5.5", "Claude Sonnet 5.5", "Fable 5.2 (1M context)".
	familyVersion = regexp.MustCompile(`^(?:claude\s+)?([a-z]+)\s+([0-9]+)(?:\.([0-9]+))?(?:\s+\([^)]*\))?$`)
)

// modelIDOfName is the Claude model id a row's name stands for ("Opus 5.5"
// is claude-opus-5-5), "" for a name that says no family and version.
func modelIDOfName(name string) string {
	m := familyVersion.FindStringSubmatch(strings.ToLower(strings.TrimSpace(name)))
	if m == nil {
		return ""
	}
	id := "claude-" + m[1] + "-" + m[2]
	if m[3] != "" {
		id += "-" + m[3]
	}
	return id
}
