package settings

import "testing"

// Every ?section= a link used before the categories still names one.
func TestSectionOf(t *testing.T) {
	for q, want := range map[string]section{
		"":            "",
		"nonsense":    "",
		"general":     secGeneral,
		"messages":    secGeneral,
		"rules":       secAgents,
		"teams":       secAgents,
		"secretary":   secBot,
		"bot":         secBot,
		"privacy":     secNetwork,
		"network":     secNetwork,
		"remote":      secNetwork,
		"storage":     secStorage,
		"diagnostics": secStorage,
		"app":         secAbout,
		"data":        secAbout,
		"about":       secAbout,
	} {
		if got := sectionOf(q); got != want {
			t.Errorf("sectionOf(%q) = %q, want %q", q, got, want)
		}
	}
}
