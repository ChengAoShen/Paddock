package nodes

import (
	"testing"

	"paddock/internal/agentd"
)

// agentcfg detects Antigravity CLI as "agy", the registry knows it as
// "antigravity": the machine's list has it once, with the version.
func TestMergeAgentsOnePerProgram(t *testing.T) {
	reg := []agentd.Agent{{ID: "antigravity", Name: "Antigravity CLI", Installed: true}, {ID: "claude", Name: "Claude Code"}}
	det := []AgentInfo{{ID: "agy", Name: "Antigravity CLI", Installed: true, Version: "1.5.25"}, {ID: "pi", Name: "Pi", Installed: true}, {ID: "pi", Name: "Pi", Installed: true}}
	out := mergeAgents(reg, det)
	seen := map[string]int{}
	for _, a := range out {
		seen[a.ID]++
		if seen[a.ID] > 1 {
			t.Errorf("%s listed twice: %+v", a.ID, out)
		}
		if a.ID == "antigravity" && a.Version != "1.5.25" {
			t.Errorf("version lost: %+v", a)
		}
	}
}
