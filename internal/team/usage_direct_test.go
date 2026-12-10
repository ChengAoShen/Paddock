package team

import (
	"encoding/json"
	"testing"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

func TestWithEstimatedCost(t *testing.T) {
	u := store.Usage{InputTokens: 1_000_000, CachedTokens: 0, OutputTokens: 100_000}
	got := withEstimatedCost(u, "claude-opus-5-5")
	// $4/M in, $20/M out: 4 + 2.
	if usd := costUSD(got.Cost); usd < 5.99 || usd > 6.01 {
		t.Errorf("cost %s", got.Cost)
	}
	// A cost the agent told is kept; no model or no price leaves none.
	told := store.Usage{InputTokens: 10, Cost: json.RawMessage(`0.25`)}
	if got := withEstimatedCost(told, "claude-opus-5-5"); string(got.Cost) != "0.25" {
		t.Errorf("told cost replaced: %s", got.Cost)
	}
	if got := withEstimatedCost(u, ""); len(got.Cost) != 0 {
		t.Errorf("priced with no model: %s", got.Cost)
	}
	if got := withEstimatedCost(u, "no-such-model-xyz"); len(got.Cost) != 0 {
		t.Errorf("priced an unknown model: %s", got.Cost)
	}
	if usd := costUSD(json.RawMessage(`{"amount":0.5,"currency":"USD"}`)); usd != 0.5 {
		t.Errorf("object cost %v", usd)
	}
	if usd := costUSD(json.RawMessage(`{"amount":0.5,"currency":"CNY"}`)); usd != 0 {
		t.Errorf("CNY counted as USD: %v", usd)
	}
}

// What a --direct session used is counted apart from the gateway's, and
// a gateway session is not counted there.
func TestDirectUsageSumsDirectSessionsOnly(t *testing.T) {
	metas := []agentd.Meta{
		{ID: "d1", Model: "claude-opus-5-5"},                // direct (not through the gateway)
		{ID: "g1", Model: "claude-opus-5-5", Gateway: true}, // in the gateway's ledger already
		{ID: "d2", Model: "claude-opus-5-5"},                // direct, no tokens told
		{ID: "d3", Model: "unpriced-model"},                 // direct, no price
	}
	use := map[string]store.Usage{
		"d1": {InputTokens: 1_000_000, OutputTokens: 100_000},
		"g1": {InputTokens: 5, OutputTokens: 5},
		"d3": {InputTokens: 10, OutputTokens: 10},
	}
	got := sumDirect(metas, func(id string) store.Usage { return use[id] })
	if got.Sessions != 2 || got.InputTokens != 1_000_010 || got.OutputTokens != 100_010 || got.Priced != 1 || got.CostUSD < 5.99 || got.CostUSD > 6.01 {
		t.Errorf("direct usage %+v", got)
	}
}
