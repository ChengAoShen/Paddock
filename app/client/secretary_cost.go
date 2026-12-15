package client

import (
	"strings"

	"paddock/internal/pricing"
)

// What the Secretary Bot costs where only API keys pay for it (billed per
// token): a rough day's cost, at list prices (internal/pricing), of a
// busy day's turns; the cheaper model of its program. A rough number for
// the person to weigh, not a bill.

// secretaryDay is a busy day of the Secretary's: its turns, each reading
// its context from the cache, some new input and an answer.
var secretaryDay = struct {
	turns int
	turn  pricing.Tokens
}{40, pricing.Tokens{Input: 3000, Output: 1500, CacheRead: 30000}}

var prices = pricing.New(nil, 0)

// modelAliases are the short names programs give their models.
var modelAliases = map[string]string{"opus": "claude-opus-5-5", "sonnet": "claude-sonnet-5-5", "haiku": "claude-haiku-5-5",
	"default": "claude-sonnet-5-5"}

// SecretaryDayCost is a rough day's cost of the Secretary on model, in
// USD; false when the model has no list price.
func SecretaryDayCost(model string) (float64, bool) {
	m := strings.TrimSpace(model)
	if a, ok := modelAliases[strings.ToLower(m)]; ok {
		m = a
	}
	turn, ok := prices.Cost(m, secretaryDay.turn)
	if !ok || turn <= 0 {
		return 0, false
	}
	return turn * float64(secretaryDay.turns), true
}

// CheaperSecretaryModel is the program's model with the lowest day's
// cost below model's, and that cost; "" when there is none.
func CheaperSecretaryModel(w *Workspace, program, model string) (string, float64) {
	cur, known := SecretaryDayCost(model)
	best, bestCost := "", 0.0
	for _, m := range OwnModels(w, program) {
		c, ok := SecretaryDayCost(m.ID)
		if !ok || m.ID == model || known && c >= cur*0.8 {
			continue
		}
		if best == "" || c < bestCost {
			best, bestCost = m.ID, c
		}
	}
	return best, bestCost
}
