package team

import (
	"testing"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
)

// A program with web search and fetch of its own (Claude Code, Codex) is
// told so in its `paddock` server's environment, which then leaves out
// web_search and web_fetch; any other program is not.
func TestBusWebTools(t *testing.T) {
	e := newEnv(t)
	for agent, own := range map[string]bool{"claude": true, "codex": true, "gemini": false, "fake": false} {
		srv := e.h.MCPServers(agentd.Meta{ID: "s-" + agent, Agent: agent})
		if len(srv) == 0 || srv[0].Name != "paddock" {
			t.Fatalf("%s: servers %+v", agent, srv)
		}
		got := false
		for _, v := range srv[0].Env {
			if v.Name == mcpbus.EnvWeb && v.Value == "own" {
				got = true
			}
		}
		if got != own {
			t.Errorf("%s: own web %v, want %v", agent, got, own)
		}
	}
}
