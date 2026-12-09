package providers

import "paddock/internal/claudebridge"

// RunMode is how account a's latest Claude Code run actually ran
// (interactive or -p, and why); false when it has had none yet.
func (p *ClaudeProvider) RunMode(a *Account) (claudebridge.RunMode, bool) {
	dir := p.dir(a.ID)
	if dir == "" {
		return claudebridge.RunMode{}, false
	}
	return p.bridge.RunModeOf(dir)
}
