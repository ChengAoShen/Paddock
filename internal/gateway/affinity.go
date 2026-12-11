package gateway

import (
	"net/http"
	"slices"
	"strings"

	"paddock/internal/modelinfo"
	"paddock/internal/pool"
	"paddock/internal/providers"
)

// Harness families used for Harness Affinity (程序亲和): automatic groups
// prefer the calling agent's native vendor/model family first and place
// cross-vendor targets behind them as automatic fallback.
const (
	HarnessClaude = "claude"
	HarnessCodex  = "codex"
	HarnessGemini = "gemini"
	HarnessGrok   = "grok"
)

// normalizeHarness maps an agent program name or harness label to its
// canonical harness family, or "" when generic/unknown.
func normalizeHarness(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "claude", "claude-code", "claudecode", "anthropic":
		return HarnessClaude
	case "codex", "openai":
		return HarnessCodex
	case "antigravity", "agy", "gemini", "gemini-cli", "google":
		return HarnessGemini
	case "grok", "grok-build", "xai":
		return HarnessGrok
	default:
		return ""
	}
}

// detectHarness identifies the calling agent's harness family from explicit
// x-paddock-agent header or wire-format cues.
func detectHarness(r *http.Request, f providers.Format) string {
	if r != nil {
		if h := normalizeHarness(r.Header.Get("x-paddock-agent")); h != "" {
			return h
		}
		if r.Header.Get("x-claude-code-session-id") != "" {
			return HarnessClaude
		}
	}
	switch f {
	case providers.Responses:
		return HarnessCodex
	case providers.Gemini:
		return HarnessGemini
	case providers.Anthropic:
		return HarnessClaude
	default:
		return ""
	}
}

// matchesHarness reports whether target t belongs to harness's native
// vendor or model family.
func matchesHarness(harness string, t Target) bool {
	if harness == "" || t.Provider == nil {
		return false
	}
	kind := strings.ToLower(t.Provider.Kind())
	id := strings.ToLower(t.Provider.ID())
	model := strings.ToLower(t.Model)
	switch harness {
	case HarnessClaude:
		if kind == "claude" || kind == "anthropic" || id == "claude" || id == "anthropic" {
			return true
		}
		return containsAny(model, "claude", "sonnet", "opus", "haiku", "fable", "mythos")
	case HarnessCodex:
		if kind == "codex" || kind == "openai-responses" || id == "codex" || id == "openai" {
			return true
		}
		return containsAny(model, "gpt-", "codex", "sol", "astra", "luna", "o1", "o3", "o4")
	case HarnessGemini:
		if kind == "antigravity" || kind == "gemini-cli" || kind == "google" || id == "antigravity" || id == "gemini-cli" || id == "google" {
			return true
		}
		return containsAny(model, "gemini", "neon", "carbon")
	case HarnessGrok:
		if kind == "grok" || id == "grok" || id == "xai" {
			return true
		}
		return strings.Contains(model, "grok")
	}
	return false
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// shouldFilterScarce reports whether ultra-scarce models (fable, mythos,
// astra) should be isolated out of targets for this request.
//
// Invariant:
//   - group/best and direct model requests NEVER filter scarce models.
//   - group/auto and group/balanced filter scarce models by default unless
//     allow_scarce is explicitly set or the user explicitly pinned a scarce
//     model in that group/tier.
func (g *Gateway) shouldFilterScarce(in *inbound) bool {
	// Tiered request via group/auto:
	if in.tierGroup == AutoGroup {
		if gr, ok := g.configured(AutoGroup); ok {
			if gr.AllowScarce {
				return false
			}
			// If the user explicitly customized this tier to a non-automatic ref
			// (e.g. heavy: "claude/claude-fable-5-2"), honor their choice.
			if gr.Tiers != nil {
				if ref := gr.Tiers.Ref(in.tier); ref != "" && !strings.HasPrefix(ref, "group/") {
					return false
				}
			}
		}
		return true
	}
	// Direct request to group/balanced:
	if id, ok := strings.CutPrefix(g.unalias(in.routeAs()), "group/"); ok && id == BalancedGroup {
		if gr, ok := g.configured(BalancedGroup); ok {
			if gr.AllowScarce {
				return false
			}
			for _, m := range gr.Models {
				if modelinfo.IsScarce(m) {
					return false
				}
			}
		}
		return true
	}
	return false
}

// filterScarceTargets removes ultra-scarce targets unless every available
// target is scarce (so a pool holding only scarce models still serves).
func filterScarceTargets(targets []Target) []Target {
	if len(targets) == 0 {
		return targets
	}
	kept := make([]Target, 0, len(targets))
	for _, t := range targets {
		if !modelinfo.IsScarce(t.Model) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		return targets
	}
	return kept
}

// shouldApplyAffinity reports whether Harness Affinity should prefer the
// calling agent's native vendor/model family before cross-vendor fallbacks.
func (g *Gateway) shouldApplyAffinity(in *inbound) bool {
	if in.harness == "" {
		return false
	}
	// Automatic group/auto always applies Harness Affinity unless opted out
	// via CrossVendor or the tier was explicitly pinned to a direct model.
	if in.tierGroup == AutoGroup {
		if gr, ok := g.configured(AutoGroup); ok {
			if gr.CrossVendor {
				return false
			}
			if gr.Tiers != nil {
				if ref := gr.Tiers.Ref(in.tier); ref != "" && !strings.HasPrefix(ref, "group/") {
					return false
				}
			}
		}
		return true
	}
	id, ok := strings.CutPrefix(g.unalias(in.routeAs()), "group/")
	if !ok || !IsAutomatic(id) || id == BestGroup {
		return false
	}
	if gr, ok := g.configured(id); ok {
		if gr.CrossVendor || replaces(gr) || len(gr.Models) > 0 {
			return false
		}
	}
	return true
}

// prioritizeHarness partitions seats into native-harness first and
// cross-vendor behind (while keeping explicit fallback targets last),
// preserving strategy and cost-tier ordering within each partition.
func prioritizeHarness(seats []seat, harness string) []seat {
	if harness == "" || len(seats) < 2 {
		return seats
	}
	hasNative := false
	for _, s := range seats {
		if !s.t.fallback && matchesHarness(harness, s.t) {
			hasNative = true
			break
		}
	}
	if !hasNative {
		return seats
	}
	bucket := func(s seat) int {
		native := matchesHarness(harness, s.t)
		switch {
		case !s.t.fallback && native:
			return 0
		case !s.t.fallback && !native:
			return 1
		case s.t.fallback && native:
			return 2
		default:
			return 3
		}
	}
	out := slices.Clone(seats)
	slices.SortStableFunc(out, func(a, b seat) int { return bucket(a) - bucket(b) })
	return out
}

// billingOf returns the pool.BillingInfo for provider p.
func (g *Gateway) billingOf(p providers.Provider) pool.BillingInfo {
	if p == nil {
		return pool.BillingInfo{Kind: pool.BillingPayg}
	}
	if b, ok := p.(providers.Biller); ok {
		return b.Billing()
	}
	switch p.Kind() {
	case "codex", "claude", "copilot", "antigravity", "gemini-cli", "grok":
		return pool.BillingInfo{Kind: pool.BillingPlan, Preset: p.Kind()}
	default:
		return pool.BillingInfo{Kind: pool.BillingPayg}
	}
}
