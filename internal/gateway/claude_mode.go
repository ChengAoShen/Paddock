package gateway

import (
	"paddock/internal/claudebridge"
	"paddock/internal/providers"
)

// RunStatus is how a Claude account's latest run actually ran: Claude
// Code's interactive mode (which Anthropic counts at about half the plan
// allowance) or -p, and why; Note is a line the page shows when the
// account fell back to -p.
type RunStatus struct {
	Mode      string `json:"mode"`
	Streaming bool   `json:"streaming,omitempty"`
	Why       string `json:"why,omitempty"`
	Version   string `json:"version,omitempty"`
	Note      string `json:"note,omitempty"`
}

// runModer is a provider that can say how an account's runs ran.
type runModer interface {
	RunMode(a *providers.Account) (claudebridge.RunMode, bool)
}

// runStatus is account a's RunStatus, nil when p can't say or a has had
// no run yet.
func runStatus(p providers.Provider, a *providers.Account) *RunStatus {
	rm, ok := p.(runModer)
	if !ok {
		return nil
	}
	m, ok := rm.RunMode(a)
	if !ok {
		return nil
	}
	return &RunStatus{Mode: m.Mode, Streaming: m.Streaming, Why: m.Why, Version: m.Version, Note: m.Note()}
}
