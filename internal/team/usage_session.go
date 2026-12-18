package team

import (
	"encoding/json"

	"paddock/internal/pricing"
	"paddock/internal/store"
)

// What a session used is what its agent tells: the tokens of each turn
// (the prompt response's usage, kept at the turn's end) and sometimes a
// cost (usage_update). An agent that tells tokens but no cost is priced
// here at list price, so usage is not shown as free.

var listPrices = pricing.New(nil, 0)

// withEstimatedCost fills a session's cost from list prices when the
// agent told none and the model has a price.
func withEstimatedCost(u store.Usage, model string) store.Usage {
	if len(u.Cost) != 0 || model == "" || u.InputTokens+u.OutputTokens == 0 {
		return u
	}
	// a cache write is priced as one, not as fresh input
	fresh := max(u.InputTokens-u.CachedTokens-u.CacheWriteTokens, 0)
	usd, ok := listPrices.Cost(model, pricing.Tokens{Input: int(fresh), Output: int(u.OutputTokens), CacheRead: int(u.CachedTokens), CacheWrite: int(u.CacheWriteTokens)})
	if !ok {
		return u
	}
	u.Cost, _ = json.Marshal(usd)
	return u
}

// SessionUsage is a session's usage, priced when the agent gave tokens but
// no cost.
func (h *Hub) SessionUsage(id string) store.Usage {
	model := ""
	if s, err := h.db.Session(id); err == nil {
		model = s.Model
	}
	if model == "" {
		if meta, err := h.m.Session(id); err == nil {
			model = meta.Model
		}
	}
	return withEstimatedCost(h.db.GetUsage(id), model)
}
