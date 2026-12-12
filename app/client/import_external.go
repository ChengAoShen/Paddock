package client

import (
	"context"
	"net/http"
	"slices"
)

type ExternalCandidate struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	KeyHint string `json:"key_hint"`
	Status  string `json:"status"`
}
type ExternalScanResult struct {
	Candidates []ExternalCandidate `json:"candidates"`
	Notes      []string            `json:"notes"`
}
type ExternalApplyResult struct {
	Added   []string `json:"added"`
	Skipped []string `json:"skipped"`
}
type ExternalImporter interface {
	ScanExternalConfigs(context.Context) (*ExternalScanResult, error)
	ApplyExternalConfigs(context.Context, []string) (*ExternalApplyResult, error)
}

func (l *Live) ScanExternalConfigs(ctx context.Context) (*ExternalScanResult, error) {
	var out ExternalScanResult
	code, err := l.call(ctx, http.MethodGet, "/paddock/import/external/scan", nil, &out)
	if code == http.StatusNotFound || code == http.StatusMethodNotAllowed {
		return nil, ErrOldHub
	}
	if err != nil {
		return nil, oldHub(err)
	}
	return &out, nil
}

func (l *Live) ApplyExternalConfigs(ctx context.Context, ids []string) (*ExternalApplyResult, error) {
	var out ExternalApplyResult
	code, err := l.call(ctx, http.MethodPost, "/paddock/import/external/apply", map[string][]string{"ids": ids}, &out)
	if code == http.StatusNotFound || code == http.StatusMethodNotAllowed {
		return nil, ErrOldHub
	}
	if err != nil {
		return nil, oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return &out, nil
}

func (m *Mock) ScanExternalConfigs(ctx context.Context) (*ExternalScanResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return &ExternalScanResult{Candidates: m.externalCandidates(), Notes: []string{}}, nil
}

// externalCandidates is called with m.mu held.
func (m *Mock) externalCandidates() []ExternalCandidate {
	candidates := []ExternalCandidate{
		{ID: "external-openrouter", Source: "CC Switch", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", KeyHint: "…4821", Status: "new"},
		{ID: "external-anthropic", Source: "Claude Code", Name: "Anthropic", BaseURL: "https://api.anthropic.com", KeyHint: "…1973", Status: "exists"},
	}
	if slices.ContainsFunc(m.st.ws.Accounts, func(a Account) bool { return a.Provider == candidates[0].ID }) {
		candidates[0].Status = "exists"
	}
	return candidates
}

func (m *Mock) ApplyExternalConfigs(ctx context.Context, ids []string) (*ExternalApplyResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := &ExternalApplyResult{Added: []string{}, Skipped: []string{}}
	m.mu.Lock()
	candidates := m.externalCandidates()
	for _, id := range ids {
		i := slices.IndexFunc(candidates, func(c ExternalCandidate) bool { return c.ID == id })
		if i < 0 || candidates[i].Status != "new" {
			result.Skipped = append(result.Skipped, id)
			continue
		}
		c := &candidates[i]
		c.Status = "exists"
		m.st.ws.Accounts = append(m.st.ws.Accounts, Account{ID: "key1", Provider: c.ID, Label: c.Name, Mask: c.KeyHint, Category: "payg", Kind: "openai-chat", Editable: true})
		result.Added = append(result.Added, id)
	}
	m.mu.Unlock()
	m.notify(Change{Kind: "workspace"})
	return result, nil
}
