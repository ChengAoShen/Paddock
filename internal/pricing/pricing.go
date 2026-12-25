// Package pricing turns token counts into money at list prices, so the
// gateway can say what each account and model would have cost on the
// vendor's pay-as-you-go API. Prices are per million tokens, in the
// currency the vendor bills; costs are reported in USD and CNY.
//
// The built-in table follows docs/QUOTAS.md (checked 2026-12-06); config
// overrides and adds to it. A model with no price costs nothing.
package pricing

import (
	"sort"
	"strings"
)

// Price is one model's list price per million tokens.
type Price struct {
	Currency string  `json:"currency,omitempty"` // USD (default) | CNY
	Input    float64 `json:"input"`
	Output   float64 `json:"output"`
	// CacheRead and CacheWrite default to 10 % and 100 % of Input.
	CacheRead  float64 `json:"cache_read,omitempty"`
	CacheWrite float64 `json:"cache_write,omitempty"`
}

// Tokens is what one request used. Input excludes cached tokens.
// CacheWrite1h is the part of CacheWrite kept an hour, priced at twice
// the input (Anthropic's 1h writes; the 5m ones are CacheWrite's price).
type Tokens struct {
	Input, Output, CacheRead, CacheWrite int
	CacheWrite1h                         int
}

// DefaultCNYPerUSD converts between the two currencies when config says nothing.
const DefaultCNYPerUSD = 7.2

// Builtin is the built-in table, keyed by normalized model name (see norm).
// A key matches the model it names and any longer name it begins.
var Builtin = map[string]Price{
	// Anthropic (cache writes at 1.25x input, the 5-minute rate)
	"claude-fable-5-2":  {Input: 8, Output: 40, CacheRead: 0.2, CacheWrite: 10},
	"claude-fable-5-1":  {Input: 10, Output: 50, CacheRead: 1, CacheWrite: 12.5},
	"claude-fable-5":    {Input: 10, Output: 50, CacheRead: 1, CacheWrite: 12.5},
	"claude-opus-5-6":   {Input: 4, Output: 20, CacheRead: 0.2, CacheWrite: 5},
	"claude-opus-5-5":   {Input: 4, Output: 20, CacheRead: 0.2, CacheWrite: 5},
	"claude-opus-5":     {Input: 5, Output: 25, CacheRead: 0.5, CacheWrite: 6.25},
	"claude-opus-4":     {Input: 5, Output: 25, CacheRead: 0.5, CacheWrite: 6.25},
	"claude-sonnet-5-6": {Input: 2, Output: 10, CacheRead: 0.1, CacheWrite: 2.5},
	"claude-sonnet-5-5": {Input: 2, Output: 10, CacheRead: 0.1, CacheWrite: 2.5},
	"claude-sonnet-5":   {Input: 2, Output: 10, CacheRead: 0.2, CacheWrite: 2.5},
	"claude-sonnet-4":   {Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75},
	"claude-haiku-5-5":  {Input: 0.1, Output: 0.5, CacheRead: 0.01, CacheWrite: 0.125},
	"claude-haiku-4-5":  {Input: 1, Output: 5, CacheRead: 0.1, CacheWrite: 1.25},
	// OpenAI
	"gpt-6-2-sol":   {Input: 2, Output: 10},
	"gpt-6-2-astra": {Input: 8, Output: 40},
	"gpt-5-3-codex": {Input: 1.75, Output: 14},
	// Google, xAI
	"gemini-4-neon":   {Input: 3, Output: 15},
	"gemini-4-carbon": {Input: 4, Output: 20},
	"grok-4-7":        {Input: 2, Output: 6},
	// Chinese vendors
	"deepseek-v4-pro":   {Currency: "CNY", Input: 9, Output: 27},
	"deepseek-v4-flash": {Currency: "CNY", Input: 2, Output: 8},
	"glm-5-4":           {Input: 1.4, Output: 4.4},
	"minimax-m4":        {Input: 0.8, Output: 3.1},
	"qwen4-max":         {Currency: "CNY", Input: 10, Output: 30},
	"hy4":               {Currency: "CNY", Input: 6, Output: 18},
	"ernie-5-1":         {Currency: "CNY", Input: 4, Output: 18},
	"step-5":            {Currency: "CNY", Input: 7, Output: 20},
	"mimo-v2-6-pro":     {Currency: "CNY", Input: 3, Output: 6},
}

// Table prices models: the built-in table with overrides on top.
type Table struct {
	prices map[string]Price
	keys   []string // longest first, for prefix matching
	rate   float64
}

// New builds a table. overrides may be nil; rate <= 0 means the default.
func New(overrides map[string]Price, rate float64) *Table {
	t := &Table{prices: map[string]Price{}, rate: rate}
	if t.rate <= 0 {
		t.rate = DefaultCNYPerUSD
	}
	for k, p := range Builtin {
		t.prices[norm(k)] = p
	}
	for k, p := range overrides {
		t.prices[norm(k)] = p
	}
	for k := range t.prices {
		t.keys = append(t.keys, k)
	}
	sort.Slice(t.keys, func(i, j int) bool {
		if len(t.keys[i]) != len(t.keys[j]) {
			return len(t.keys[i]) > len(t.keys[j])
		}
		return t.keys[i] < t.keys[j]
	})
	return t
}

// Rate is CNY per USD.
func (t *Table) Rate() float64 { return t.rate }

// norm lowercases a model name, drops a provider prefix and a context
// suffix, and spells dots and underscores as dashes, so claude-opus-5.5,
// copilot/claude-opus-5-5 and claude-opus-5-5[1m] find one price.
func norm(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	m = strings.TrimSuffix(m, "[1m]")
	return strings.NewReplacer(".", "-", "_", "-", " ", "-").Replace(m)
}

// Lookup finds a model's price: by its exact name, else the longest key
// that begins it at a word boundary.
func (t *Table) Lookup(model string) (Price, bool) {
	m := norm(model)
	if p, ok := t.prices[m]; ok {
		return p, true
	}
	for _, k := range t.keys {
		if strings.HasPrefix(m, k) && (len(m) == len(k) || m[len(k)] == '-') {
			return t.prices[k], true
		}
	}
	return Price{}, false
}

// Cost is what u cost on model, in USD. ok is false when it has no price.
func (t *Table) Cost(model string, u Tokens) (usd float64, ok bool) {
	p, ok := t.Lookup(model)
	if !ok {
		return 0, false
	}
	cr, cw := p.CacheRead, p.CacheWrite
	if cr == 0 {
		cr = p.Input / 10
	}
	if cw == 0 {
		cw = p.Input
	}
	hour := min(max(u.CacheWrite1h, 0), u.CacheWrite)
	amt := (float64(u.Input)*p.Input + float64(u.Output)*p.Output +
		float64(u.CacheRead)*cr + float64(u.CacheWrite-hour)*cw + float64(hour)*2*p.Input) / 1e6
	if strings.EqualFold(p.Currency, "CNY") {
		amt /= t.rate
	}
	return amt, true
}

// CNY converts a USD amount.
func (t *Table) CNY(usd float64) float64 { return usd * t.rate }
