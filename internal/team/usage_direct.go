package team

import (
	"encoding/json"
	"strings"

	"paddock/internal/agentd"
	"paddock/internal/pricing"
	"paddock/internal/store"
)

// A session run --direct goes around Paddock's gateway, so the gateway's
// ledger never sees it. What it used is what the agent tells: the tokens
// of each turn (the prompt response's usage, kept at the turn's end) and
// sometimes a cost (usage_update). An agent that tells tokens but no cost
// is priced here at list price, so usage is not shown as free.

var listPrices = pricing.New(nil, 0)

// DirectUsage is what the sessions run directly used, summed (GET
// /v1/usage/direct). CostUSD is as the agents told it, else list price
// for the model; Priced is how many sessions had a cost either way.
type DirectUsage struct {
	Sessions     int   `json:"sessions"`
	Priced       int   `json:"priced"`
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
	CachedTokens int64 `json:"cached_tokens"`
	// CacheWriteTokens is the part of InputTokens written to the cache.
	CacheWriteTokens int64   `json:"cache_write_tokens,omitempty"`
	CostUSD          float64 `json:"cost_usd"`
}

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

// costUSD is a cost as an agent tells it (a number, or {amount,
// currency}) in dollars; 0 when absent or in another currency.
func costUSD(raw json.RawMessage) float64 {
	var n float64
	if len(raw) == 0 || json.Unmarshal(raw, &n) == nil {
		return n
	}
	var c struct {
		Amount   float64 `json:"amount"`
		Currency string  `json:"currency"`
	}
	if json.Unmarshal(raw, &c) == nil && (c.Currency == "" || strings.EqualFold(c.Currency, "USD")) {
		return c.Amount
	}
	return 0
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

// DirectUsage sums the usage of every session that ran directly.
func (h *Hub) DirectUsage() DirectUsage {
	metas, _ := h.m.Sessions()
	return sumDirect(metas, h.db.GetUsage)
}

// sumDirect sums the usage of the metas that ran directly.
func sumDirect(metas []agentd.Meta, usage func(id string) store.Usage) DirectUsage {
	var out DirectUsage
	for _, meta := range metas {
		if meta.Gateway { // its requests are in the gateway's ledger
			continue
		}
		u := usage(meta.ID)
		if u.InputTokens+u.OutputTokens == 0 && len(u.Cost) == 0 {
			continue
		}
		u = withEstimatedCost(u, meta.Model)
		out.Sessions++
		out.InputTokens += u.InputTokens
		out.OutputTokens += u.OutputTokens
		out.CachedTokens += u.CachedTokens
		out.CacheWriteTokens += u.CacheWriteTokens
		if len(u.Cost) != 0 {
			out.Priced++
			out.CostUSD += costUSD(u.Cost)
		}
	}
	return out
}
