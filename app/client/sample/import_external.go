package sample

import (
	"context"
	"slices"

	"paddock/app/client"
)

func (m *Mock) ScanExternalConfigs(ctx context.Context) (*client.ExternalScanResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return &client.ExternalScanResult{Candidates: m.externalCandidates(), Notes: []string{}}, nil
}

// externalCandidates is called with m.mu held.
func (m *Mock) externalCandidates() []client.ExternalCandidate {
	candidates := []client.ExternalCandidate{
		{ID: "external-openrouter", Source: "CC Switch", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", KeyHint: "…4821", Status: "new"},
		{ID: "external-anthropic", Source: "Claude Code", Name: "Anthropic", BaseURL: "https://api.anthropic.com", KeyHint: "…1973", Status: "exists"},
	}
	if slices.ContainsFunc(m.st.ws.Accounts, func(a client.Account) bool { return a.Provider == candidates[0].ID }) {
		candidates[0].Status = "exists"
	}
	return candidates
}

func (m *Mock) ApplyExternalConfigs(ctx context.Context, ids []string) (*client.ExternalApplyResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := &client.ExternalApplyResult{Added: []string{}, Skipped: []string{}}
	m.mu.Lock()
	candidates := m.externalCandidates()
	for _, id := range ids {
		i := slices.IndexFunc(candidates, func(c client.ExternalCandidate) bool { return c.ID == id })
		if i < 0 || candidates[i].Status != "new" {
			result.Skipped = append(result.Skipped, id)
			continue
		}
		c := &candidates[i]
		c.Status = "exists"
		m.st.ws.Accounts = append(m.st.ws.Accounts, client.Account{ID: "key1", Provider: c.ID, Label: c.Name, Mask: c.KeyHint, Category: "payg", Kind: "openai-chat", Editable: true})
		result.Added = append(result.Added, id)
	}
	m.mu.Unlock()
	m.notify(client.Change{Kind: "workspace"})
	return result, nil
}
