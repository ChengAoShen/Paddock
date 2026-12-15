package client

import (
	"context"
	"net/http"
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
	if missingRoute(code) {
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
	if missingRoute(code) {
		return nil, ErrOldHub
	}
	if err != nil {
		return nil, oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return &out, nil
}
