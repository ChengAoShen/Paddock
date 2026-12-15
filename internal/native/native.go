// Package native holds Paddock's built-in drivers of agents' own
// protocols, each served as ACP so agentd runs them like any agent:
// Claude Code's stream-json (the Claude Agent SDK's protocol) and Codex's
// app-server. Every session of those two programs runs through its driver
// (agentcfg.Agent.Native; docs/AGENTS.md says why there is no other way).
package native

import (
	"fmt"

	"paddock/internal/native/claude"
	"paddock/internal/native/codex"
)

// Main serves driver ("claude" or "codex") on stdin and stdout.
func Main(driver string) error {
	switch driver {
	case "claude":
		return claude.Main()
	case "codex":
		return codex.Main()
	}
	return fmt.Errorf("no native driver %q (claude, codex)", driver)
}
