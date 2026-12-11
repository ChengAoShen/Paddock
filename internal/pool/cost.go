package pool

import (
	"fmt"
	"strings"
	"time"
)

// CostTier classifies an account's marginal cost for smart routing.
// Lower Rank is consumed first:
//
//  1. expiring_sub: periodic subscription with a verified future ResetAt
//     within expiringHorizon, scored by remaining% / hoursToReset.
//  2. regular_sub: periodic subscription whose ResetAt is >24h away or
//     unknown (degraded — never given artificial expiry urgency), or free
//     daily/monthly quota.
//  3. payg_credits: pay-as-you-go API keys and subscriptions currently
//     spending overflow Credits past a used-up plan window.
//  4. local: local inference servers (Ollama, LM Studio).
type CostTier string

const (
	CostExpiringSub CostTier = "expiring_sub"
	CostRegularSub  CostTier = "regular_sub"
	CostPaygCredits CostTier = "payg_credits"
	CostLocal       CostTier = "local"
)

// Rank returns the 1..4 ordering rank for a CostTier.
func (t CostTier) Rank() int {
	switch t {
	case CostExpiringSub:
		return 1
	case CostRegularSub:
		return 2
	case CostPaygCredits:
		return 3
	case CostLocal:
		return 4
	default:
		return 3
	}
}

// BillingKind describes how a provider bills requests.
type BillingKind string

const (
	BillingPlan  BillingKind = "plan"  // periodic subscription / coding plan
	BillingFree  BillingKind = "free"  // free daily/monthly quota
	BillingPayg  BillingKind = "payg"  // pay-as-you-go API key
	BillingLocal BillingKind = "local" // local inference server
)

// BillingInfo is the billing metadata a provider exposes to the pool.
type BillingInfo struct {
	Kind   BillingKind
	Preset string // e.g. "zhipu", "zai", "bailian", "xiaomi", "deepseek", "stepfun"
	Plan   string // e.g. "coding", "token-plan", "plan-cn", "api"
}

// Costed is an optional Candidate interface exposing BillingInfo so the
// pool's cost ladder and off-peak discount schedules can classify it.
type Costed interface {
	Billing() BillingInfo
}

// Thresholds for the heterogeneous quota brain.
const (
	// LongWindowProtectThreshold is the weekly/monthly window used percent
	// above which light/routine requests automatically route around the
	// account, reserving the remaining quota for heavy or explicit work.
	LongWindowProtectThreshold = 85.0

	// ExpiringHorizon is the reset window within which a periodic
	// subscription with a verified ResetAt enters CostExpiringSub.
	ExpiringHorizon = 24 * time.Hour

	// IdleExpiringHorizon and IdleExpiringMinRemain define when a periodic
	// subscription emits an idle_expiring_quota signal for workflow/planner.
	IdleExpiringHorizon   = 4 * time.Hour
	IdleExpiringMinRemain = 35.0
)

// AccountCost is the computed cost classification and guard state for an
// account at a point in time.
type AccountCost struct {
	Tier                CostTier `json:"cost_tier"`
	Rank                int      `json:"-"`
	Label               string   `json:"tier_label,omitempty"`
	Reason              string   `json:"tier_reason,omitempty"`
	Score               float64  `json:"-"` // urgency score (remaining% / hours / discount)
	RemainingPct        float64  `json:"-"` // -1 when unknown
	SoonestReset        time.Time
	LongWindowProtected bool    `json:"long_window_protected,omitempty"`
	OffPeak             bool    `json:"off_peak,omitempty"`
	Discount            float64 `json:"-"` // 1.0 = normal, 0.5 = 50% cost, 2.0 = peak surcharge
	IdleExpiring        bool    `json:"idle_expiring,omitempty"`
}

// ExpiringQuota describes an account with verified expiring subscription
// quota suitable for opportunistic background / scheduled work.
type ExpiringQuota struct {
	Provider     string    `json:"provider"`
	AccountID    string    `json:"account_id"`
	Account      string    `json:"account"`
	RemainingPct float64   `json:"remaining_percent"`
	ResetAt      time.Time `json:"reset_at"`
	HoursLeft    float64   `json:"hours_left"`
	UrgencyScore float64   `json:"urgency_score"`
	OffPeak      bool      `json:"off_peak,omitempty"`
}

// OrderOptions configures OrderWithOptions.
type OrderOptions struct {
	Model string
	// LightOrRoutine marks light/standard/background requests so accounts
	// with a long window (week/month) >= LongWindowProtectThreshold are
	// routed around when healthier candidates exist.
	LightOrRoutine bool
}

var beijingZone = time.FixedZone("CST", 8*3600)

// DiscountMultiplier returns the effective cost multiplier (1.0 normal,
// <1.0 off-peak discount, >1.0 peak surcharge) for vendors with known
// time-of-day schedules (see docs/QUOTAS.md).
func DiscountMultiplier(preset, plan string, now time.Time) (mult float64, offPeak bool, reason string) {
	bj := now.In(beijingZone)
	wd := bj.Weekday()
	hour := bj.Hour()
	weekend := wd == time.Saturday || wd == time.Sunday

	switch strings.ToLower(preset) {
	case "zhipu", "zai":
		if plan == "" || plan == "coding" {
			// Peak: weekdays 14:00-18:00 Beijing time; off-peak & weekends: 0.5x.
			if weekend || hour < 14 || hour >= 18 {
				return 0.5, true, "off-peak 0.5x"
			}
		}
	case "bailian":
		if plan == "token-plan" {
			// Night discount: 22:00-08:00 Beijing time.
			if hour >= 22 || hour < 8 {
				return 0.5, true, "night off-peak 0.5x"
			}
		}
	case "xiaomi":
		if strings.HasPrefix(plan, "plan") {
			// Night discount: 00:00-08:00 Beijing time (0.8x).
			if hour < 8 {
				return 0.8, true, "night off-peak 0.8x"
			}
		}
	case "deepseek":
		// Peak: weekdays 09:00-12:00 and 14:00-18:00 Beijing time; off-peak: 0.5x.
		if weekend || hour < 9 || (hour >= 12 && hour < 14) || hour >= 18 {
			return 0.5, true, "off-peak 0.5x"
		}
	case "stepfun":
		if strings.HasPrefix(plan, "plan") {
			// Peak: weekdays 09:00-18:00 Beijing time (2.0x on step-5).
			if !weekend && hour >= 9 && hour < 18 {
				return 2.0, false, "peak 2x"
			}
		}
	}
	return 1.0, false, ""
}

// isLongWindow reports whether w is a multi-day (weekly/monthly) window.
func isLongWindow(w Window) bool {
	if w.Kind == KindWeek || w.Kind == KindMonth {
		return true
	}
	return w.Minutes >= 3*24*60
}

// LongWindowUsed returns the fullest active weekly/monthly window limiting
// model at now, and whether any such window exists.
func (s *State) LongWindowUsed(model string, now time.Time) (used float64, reset time.Time, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.windows {
		if w.Kind == KindBalance || !isLongWindow(w) || !w.Counts(model) {
			continue
		}
		if !w.ResetAt.IsZero() && !w.ResetAt.After(now) {
			continue
		}
		if !ok || w.UsedPercent > used {
			used, reset, ok = w.UsedPercent, w.ResetAt, true
		}
	}
	return used, reset, ok
}

// OnOverflowCredits reports whether the account currently has a spent
// whole-plan time window and is continuing via overflow Credits.
func (s *State) OnOverflowCredits(model string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.credits == nil || !s.credits.On {
		return false
	}
	for _, w := range s.windows {
		if !w.Counts(model) || !s.onCreditsLocked(w) {
			continue
		}
		if w.UsedPercent >= 100 && (w.ResetAt.IsZero() || w.ResetAt.After(now)) {
			return true
		}
	}
	return false
}

// bestExpiringWindowLocked inspects non-balance windows limiting model.
// It returns:
//   - best: active window with verified future ResetAt and highest remaining%/hours
//   - hasPlanWindow: whether any non-balance window exists (active or recently renewed)
//   - hasReset: whether any active window has a verified future ResetAt
//   - hasRenewed: whether a non-balance window with a known ResetAt has already rolled over
func (s *State) bestExpiringWindowLocked(model string, now time.Time) (best Window, hasPlanWindow, hasReset, hasRenewed bool) {
	bestRate := -1.0
	for _, w := range s.windows {
		if w.Kind == KindBalance || !w.Counts(model) {
			continue
		}
		hasPlanWindow = true
		if !w.ResetAt.IsZero() && !w.ResetAt.After(now) {
			hasRenewed = true
			continue
		}
		if w.ResetAt.IsZero() {
			continue
		}
		hasReset = true
		hours := max(w.ResetAt.Sub(now).Hours(), 0.1)
		rem := max(100-w.UsedPercent, 0)
		rate := rem / hours
		if bestRate < 0 || rate > bestRate {
			best, bestRate = w, rate
		}
	}
	return best, hasPlanWindow, hasReset, hasRenewed
}

// ClassifyAccount computes the account's cost tier, urgency score, off-peak
// status, long-window protection flag, and idle-expiring signal.
//
// Invariant: an account with no verified future ResetAt NEVER receives
// CostExpiringSub or IdleExpiring; it degrades cleanly to CostRegularSub
// (for subscriptions) or CostPaygCredits (for API keys).
func ClassifyAccount(s *State, info BillingInfo, model string, now time.Time) AccountCost {
	mult, offPeak, offReason := DiscountMultiplier(info.Preset, info.Plan, now)
	res := AccountCost{
		RemainingPct: -1,
		OffPeak:      offPeak,
		Discount:     mult,
	}

	s.mu.Lock()
	bestExp, hasPlanWindow, hasReset, hasRenewed := s.bestExpiringWindowLocked(model, now)
	fullest, hasFull := s.fullestWindowLocked(func(w Window) bool { return w.Counts(model) })
	onOverflow := false
	if s.credits != nil && s.credits.On {
		for _, w := range s.windows {
			if w.Counts(model) && s.onCreditsLocked(w) && w.UsedPercent >= 100 && (w.ResetAt.IsZero() || w.ResetAt.After(now)) {
				onOverflow = true
				break
			}
		}
	}
	var longUsed float64
	hasLong := false
	for _, w := range s.windows {
		if w.Kind == KindBalance || !isLongWindow(w) || !w.Counts(model) {
			continue
		}
		if !w.ResetAt.IsZero() && !w.ResetAt.After(now) {
			continue
		}
		if !hasLong || w.UsedPercent > longUsed {
			longUsed, hasLong = w.UsedPercent, true
		}
	}
	s.mu.Unlock()

	if hasFull {
		res.RemainingPct = max(100-fullest.UsedPercent, 0)
	}
	if hasLong && !onOverflow && longUsed >= LongWindowProtectThreshold && longUsed < 100 {
		res.LongWindowProtected = true
	}

	// Infer BillingKind when caller did not provide Costed metadata, or when
	// a custom key provider reports real periodic time windows (5h/week/month).
	kind := info.Kind
	if kind == "" || (kind == BillingPayg && hasPlanWindow) {
		if hasPlanWindow {
			kind = BillingPlan
		} else {
			kind = BillingPayg
		}
	}

	// Local models always go to Tier 4.
	if kind == BillingLocal {
		res.Tier = CostLocal
		res.Rank = res.Tier.Rank()
		res.Label = "local"
		res.Reason = "local inference"
		return res
	}

	// Overflow Credits on a spent subscription belong in Tier 3 (payg_credits)
	// so healthy periodic subscriptions are always preferred first.
	if onOverflow {
		res.Tier = CostPaygCredits
		res.Rank = res.Tier.Rank()
		res.Label = "credits"
		res.Reason = "on overflow credits"
		return res
	}

	// Pay-as-you-go API keys belong in Tier 3 (payg_credits).
	if kind == BillingPayg {
		res.Tier = CostPaygCredits
		res.Rank = res.Tier.Rank()
		if offPeak {
			res.Label = "payg_offpeak"
			res.Reason = "payg (" + offReason + ")"
			res.Score = 1.0 / mult
		} else {
			res.Label = "payg"
			res.Reason = "pay-as-you-go API"
		}
		return res
	}

	// Free daily/monthly quota belongs in Tier 2 (regular_sub) unless it has a
	// verified short-horizon expiring window.
	if kind == BillingFree && !hasReset {
		res.Tier = CostRegularSub
		res.Rank = res.Tier.Rank()
		res.Label = "free"
		res.Reason = "free tier"
		return res
	}

	// Periodic subscription (BillingPlan / BillingFree with reset):
	// Only accounts with a verified future ResetAt can enter CostExpiringSub
	// or get expiry urgency scoring. Without ResetAt, degrade to CostRegularSub.
	if hasReset {
		hours := max(bestExp.ResetAt.Sub(now).Hours(), 0.1)
		rem := max(100-bestExp.UsedPercent, 0)
		// Respect the strictest active window's remaining headroom if a long
		// window has less left than the short window.
		effRem := rem
		if hasFull {
			effRem = min(effRem, max(100-fullest.UsedPercent, 0))
		}
		res.SoonestReset = bestExp.ResetAt

		if bestExp.ResetAt.Sub(now) <= ExpiringHorizon {
			res.Tier = CostExpiringSub
			res.Rank = res.Tier.Rank()
			res.Score = (effRem / hours) / mult
			res.Label = "expiring_sub"
			res.Reason = fmt.Sprintf("resets in %.1fh (%.0f%% left)", hours, effRem)
			if offPeak {
				res.Reason += ", " + offReason
			}
			if !res.LongWindowProtected && bestExp.ResetAt.Sub(now) <= IdleExpiringHorizon && effRem >= IdleExpiringMinRemain {
				res.IdleExpiring = true
			}
		} else {
			res.Tier = CostRegularSub
			res.Rank = res.Tier.Rank()
			// Long-horizon periodic subscription: modest positive score for
			// known-reset subs (ahead of reset-unknown degraded subs) boosted
			// by off-peak discount.
			res.Score = (1.0 + effRem/hours) / mult
			if offPeak {
				res.Label = "offpeak_sub"
				res.Reason = fmt.Sprintf("resets in %.0fh, %s", hours, offReason)
			} else {
				res.Label = "regular_sub"
				res.Reason = fmt.Sprintf("resets in %.0fh (%.0f%% left)", hours, effRem)
			}
		}
		if res.LongWindowProtected {
			res.Reason = fmt.Sprintf("long window %.0f%% used (protected); %s", longUsed, res.Reason)
		}
		return res
	}

	// Recently renewed window (rolled over to fresh 0% before next poll):
	// healthy regular_sub on par with other fresh subscriptions.
	if hasRenewed {
		res.Tier = CostRegularSub
		res.Rank = res.Tier.Rank()
		res.RemainingPct = 100
		res.Score = 100.0 / mult
		res.Label = "regular_sub"
		res.Reason = "window renewed"
		return res
	}

	// Degraded path: periodic subscription with unknown/uncertain ResetAt.
	res.Tier = CostRegularSub
	res.Rank = res.Tier.Rank()
	res.Score = 0
	if offPeak {
		res.Label = "offpeak_sub"
		res.Reason = offReason + " (reset unknown)"
		res.Score = 1.0 / mult
	} else {
		res.Label = "regular_sub"
		res.Reason = "reset time unknown (degraded)"
	}
	if res.LongWindowProtected {
		res.Reason = fmt.Sprintf("long window %.0f%% used (protected); %s", longUsed, res.Reason)
	}
	return res
}
