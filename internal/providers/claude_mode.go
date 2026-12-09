package providers

import "paddock/internal/claudebridge"

// RunMode is how account a's latest Claude Code run actually ran
// (interactive or -p, and why); false when it has had none yet.
func (p *ClaudeProvider) RunMode(a *Account) (claudebridge.RunMode, bool) {
	p.mu.RLock()
	dir, ok := p.dirs[a.ID]
	p.mu.RUnlock()
	if !ok {
		return claudebridge.RunMode{}, false
	}
	return p.bridge.RunModeOf(dir)
}
