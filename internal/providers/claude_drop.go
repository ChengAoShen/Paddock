package providers

// Drop ends the Claude Code runs kept for a Paddock session whose
// conversation is over (claudebridge.Bridge.Drop); it says how many.
func (p *ClaudeProvider) Drop(session string) int { return p.bridge.Drop(session) }
