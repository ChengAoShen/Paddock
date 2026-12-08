package team

import (
	"regexp"
	"strings"
	"testing"

	"paddock/internal/store"
)

// Every brief that names bus tools says how they are named in Claude Code
// (mcp__paddock__<tool>), or the agent calls the bare name and fails.
func TestPromptsSayHowToolsAreNamed(t *testing.T) {
	lead, w := store.Session{Name: "Lead"}, store.Session{Name: "Ann"}
	h := newEnv(t).h
	for name, p := range map[string]string{
		"lead":      h.leadPrompt(lead, CreateTeamRequest{}),
		"versions":  h.versionsLeadPrompt(lead, []store.Session{w}),
		"worker":    workerPrompt(w, lead, "do it"),
		"secretary": secretaryBrief(SecretarySettings{}),
	} {
		if !strings.Contains(p, "mcp__paddock__<tool>") {
			t.Errorf("%s prompt does not say how the tools are named:\n%s", name, p)
		}
	}
	if p := workerPrompt(w, lead, "do it"); !briefShape.MatchString(p) {
		t.Errorf("the worker prompt no longer matches the app's brief pattern: %q", p)
	}
}

var briefShape = regexp.MustCompile(`(?s)^You are "[^"\n]*".*?\n\n## Task\n\n`)
