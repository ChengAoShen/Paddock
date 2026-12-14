package nui

// agentEfforts are the reasoning efforts the programs take (the new-
// conversation menu's own list, newmenu/member.go, says the same).
var agentEfforts = map[string][]string{
	"claude":   {"low", "medium", "high"},
	"codex":    {"minimal", "low", "medium", "high"},
	"opencode": {"low", "medium", "high"},
}

// EffortsOf is the reasoning efforts program takes; none for a program
// with no such setting.
func EffortsOf(program string) []string { return agentEfforts[program] }
