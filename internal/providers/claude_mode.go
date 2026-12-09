package providers

import "paddock/internal/claudebridge"

// RunMode is how account a's latest Claude Code run actually ran
// (interactive or -p, and why); false when it has had none yet. The own
// login's home is "" (Claude Code's default), a home like any other here:
// its runs are kept under "" too (Turn.ConfigDir), so the Subscriptions
// card of the own login showed no run mode at all.
func (p *ClaudeProvider) RunMode(a *Account) (claudebridge.RunMode, bool) {
	p.mu.RLock()
	_, dir, ok := p.r.person(a.ID)
	p.mu.RUnlock()
	if !ok {
		return claudebridge.RunMode{}, false
	}
	return p.bridge.RunModeOf(dir)
}
