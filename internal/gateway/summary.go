package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"paddock/internal/modelinfo"
	"paddock/internal/pool"
	"paddock/internal/providers"
)

// PoolSummary is a compact, live view of the quota pool designed for the
// lead agent, Bot planner, delegate, and workflow rules to pick the right
// program/model BEFORE starting a session and to spot expiring quota.
type PoolSummary struct {
	At           time.Time                        `json:"at"`
	Providers    []ProviderSummary                `json:"providers"`
	Harnesses    map[string]HarnessRecommendation `json:"harnesses,omitempty"`
	IdleExpiring []pool.ExpiringQuota             `json:"idle_expiring,omitempty"`
}

// ProviderSummary aggregates live headroom for one provider.
type ProviderSummary struct {
	ID                string    `json:"id"`
	Kind              string    `json:"kind"`
	BillingKind       string    `json:"billing_kind"`
	HealthyAccounts   int       `json:"healthy_accounts"`
	ProtectedAccounts int       `json:"protected_accounts,omitempty"`
	RestingAccounts   int       `json:"resting_accounts,omitempty"`
	BestRemainingPct  float64   `json:"best_remaining_percent"` // -1 when unknown
	SoonestResetAt    time.Time `json:"soonest_reset_at,omitzero"`
	CostTier          string    `json:"cost_tier,omitempty"`
	OffPeak           bool      `json:"off_peak,omitempty"`
	RecommendedModel  string    `json:"recommended_model,omitempty"`
	Models            []string  `json:"models,omitempty"`
}

// HarnessRecommendation names the best healthy native (provider, model,
// account) currently available for one agent harness (codex, claude, gemini).
type HarnessRecommendation struct {
	Harness      string    `json:"harness"`
	Provider     string    `json:"provider"`
	Model        string    `json:"model"`
	AccountID    string    `json:"account_id"`
	Account      string    `json:"account"`
	RemainingPct float64   `json:"remaining_percent"`
	CostTier     string    `json:"cost_tier"`
	Reason       string    `json:"reason,omitempty"`
	ResetAt      time.Time `json:"reset_at,omitzero"`
}

// IdleExpiringQuotas returns periodic subscription accounts with a verified
// future ResetAt within pool.IdleExpiringHorizon and >= pool.IdleExpiringMinRemain
// remaining, sorted by urgency score descending.
func (g *Gateway) IdleExpiringQuotas(now time.Time) []pool.ExpiringQuota {
	var out []pool.ExpiringQuota
	for _, p := range g.provs() {
		bill := g.billingOf(p)
		for _, a := range p.Accounts() {
			if a.State.Resting(now) {
				continue
			}
			if spent, _ := a.State.Spent(""); spent {
				continue
			}
			c := pool.ClassifyAccount(&a.State, bill, "", now)
			if !c.IdleExpiring || c.SoonestReset.IsZero() {
				continue
			}
			hours := max(c.SoonestReset.Sub(now).Hours(), 0.01)
			out = append(out, pool.ExpiringQuota{
				Provider:     p.ID(),
				AccountID:    a.ID,
				Account:      a.Label,
				RemainingPct: c.RemainingPct,
				ResetAt:      c.SoonestReset,
				HoursLeft:    hours,
				UrgencyScore: c.Score,
				OffPeak:      c.OffPeak,
			})
		}
	}
	slices.SortFunc(out, func(a, b pool.ExpiringQuota) int {
		switch {
		case a.UrgencyScore > b.UrgencyScore:
			return -1
		case a.UrgencyScore < b.UrgencyScore:
			return 1
		default:
			return strings.Compare(a.Provider+"/"+a.AccountID, b.Provider+"/"+b.AccountID)
		}
	})
	return out
}

// PoolSummary computes the live pool balance summary, per-harness native
// recommendations (excluding ultra-scarce models), and idle expiring quotas.
func (g *Gateway) PoolSummary(ctx context.Context) PoolSummary {
	now := pool.Now()
	out := PoolSummary{
		At:           now,
		Harnesses:    map[string]HarnessRecommendation{},
		IdleExpiring: g.IdleExpiringQuotas(now),
	}
	for _, p := range g.provs() {
		bill := g.billingOf(p)
		models := filterChatModels(p.Models(ctx))
		ps := ProviderSummary{
			ID:               p.ID(),
			Kind:             p.Kind(),
			BillingKind:      string(bill.Kind),
			BestRemainingPct: -1,
			Models:           models,
			RecommendedModel: pickRecommendedModel(models),
		}
		bestRank := 99
		for _, a := range p.Accounts() {
			if a.State.Resting(now) {
				ps.RestingAccounts++
				continue
			}
			if spent, _ := a.State.Spent(""); spent {
				ps.RestingAccounts++
				continue
			}
			c := pool.ClassifyAccount(&a.State, bill, "", now)
			if c.LongWindowProtected {
				ps.ProtectedAccounts++
			}
			ps.HealthyAccounts++
			if c.OffPeak {
				ps.OffPeak = true
			}
			if c.Rank < bestRank {
				bestRank = c.Rank
				ps.CostTier = string(c.Tier)
			}
			if c.RemainingPct >= 0 && (ps.BestRemainingPct < 0 || c.RemainingPct > ps.BestRemainingPct) {
				ps.BestRemainingPct = c.RemainingPct
			}
			if !c.SoonestReset.IsZero() && (ps.SoonestResetAt.IsZero() || c.SoonestReset.Before(ps.SoonestResetAt)) {
				ps.SoonestResetAt = c.SoonestReset
			}
		}
		out.Providers = append(out.Providers, ps)
	}

	// Compute live native recommendation for each main agent harness using
	// group/balanced's real routing logic (non-scarce, harness-affine, cost-tiered).
	for _, h := range []string{HarnessCodex, HarnessClaude, HarnessGemini} {
		if rec, ok := g.recommendForHarness(ctx, h, now); ok {
			out.Harnesses[h] = rec
		}
	}
	return out
}

func (g *Gateway) recommendForHarness(ctx context.Context, harness string, now time.Time) (HarnessRecommendation, bool) {
	targets := g.Resolve(ctx, "group/"+BalancedGroup)
	targets = filterScarceTargets(targets)
	if len(targets) == 0 {
		return HarnessRecommendation{}, false
	}
	in := &inbound{model: "group/" + BalancedGroup, harness: harness}
	p := g.plan(in, targets, 0)
	if len(p.ordered) == 0 {
		return HarnessRecommendation{}, false
	}
	best := p.ordered[0]
	c := pool.ClassifyAccount(&best.a.State, best.billing, best.t.Model, now)
	return HarnessRecommendation{
		Harness:      harness,
		Provider:     best.t.Provider.ID(),
		Model:        best.t.Model,
		AccountID:    best.a.ID,
		Account:      best.a.Label,
		RemainingPct: c.RemainingPct,
		CostTier:     string(c.Tier),
		Reason:       c.Reason,
		ResetAt:      c.SoonestReset,
	}, true
}

func filterChatModels(models []string) []string {
	var out []string
models:
	for _, m := range models {
		low := strings.ToLower(m)
		for _, w := range notChat {
			if strings.Contains(low, w) {
				continue models
			}
		}
		out = append(out, m)
	}
	return out
}

// pickRecommendedModel picks the best non-scarce main coding model for a
// provider (preferring main coding band 2, then non-scarce flagship band 3,
// then strongest non-scarce).
func pickRecommendedModel(models []string) string {
	var band2, nonScarce []string
	for _, m := range models {
		if modelinfo.IsScarce(m) {
			continue
		}
		nonScarce = append(nonScarce, m)
		if modelinfo.Band(m) == 2 {
			band2 = append(band2, m)
		}
	}
	if len(band2) > 0 {
		return modelinfo.Strongest(band2)
	}
	if len(nonScarce) > 0 {
		return modelinfo.Strongest(nonScarce)
	}
	return modelinfo.Strongest(models)
}

func (g *Gateway) poolSummaryHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(g.PoolSummary(r.Context()))
}

// ensure providers import stays referenced when extended
var _ providers.Provider

// poolChanged signals the local Hub to refresh subscription availability.
func (g *Gateway) poolChanged() {
	if path := SettingsPath(); path != "" {
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), "pool.changed"), nil, 0o600); err != nil {
			g.log.Warn("could not signal pool change", "error", err)
		}
	}
}
