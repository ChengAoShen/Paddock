package team

import (
	"encoding/json"
	"testing"

	"paddock/internal/store"
)

func TestWithEstimatedCost(t *testing.T) {
	u := store.Usage{InputTokens: 1_000_000, CachedTokens: 0, OutputTokens: 100_000}
	got := withEstimatedCost(u, "claude-opus-5-5")
	// $4/M in, $20/M out: 4 + 2.
	var usd float64
	if json.Unmarshal(got.Cost, &usd) != nil || usd < 5.99 || usd > 6.01 {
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
}
