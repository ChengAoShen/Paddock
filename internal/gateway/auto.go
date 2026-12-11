package gateway

// Automatic groups (自动分组): group/auto, group/best, group/balanced and
// group/fast exist without any setup, computed afresh on every use from
// the models the pool's accounts serve now, so they follow accounts as
// they come and go.
//
//   - best: every model, strongest first (modelinfo's strength ranking);
//     a request fails over down the ranking.
//   - fast: the light models (haiku, mini, flash…), the most capable of
//     them first, then the rest weakest first.
//   - balanced: the models below the strongest class and above the light
//     one, strongest first, then the strongest class, then the light.
//   - auto: routes by difficulty (difficulty.go): light → group/fast,
//     standard → group/balanced, heavy → group/best.
//
// Within each model the account is chosen as for any group (smart by
// default: pool.OrderFor, stickiness), but a weaker model's account is
// never put before a stronger model's (rankSeats): the ranking is the
// point of the group.
//
// A group of the same id in gateway.json customises one: for auto, its
// tiers (the app writes all three, the unpinned ones naming the automatic
// groups); for the others, Models pinned in front of the ranking when
// Auto is set, else the configured group replaces the automatic one.
// Removing the configured group resets it to automatic.

import (
	"context"
	"slices"
	"strings"

	"paddock/internal/config"
	"paddock/internal/modelinfo"
)

// The automatic groups' ids.
const (
	AutoGroup     = "auto"
	BestGroup     = "best"
	BalancedGroup = "balanced"
	FastGroup     = "fast"
)

// AutomaticGroups are the automatic groups' ids, in the order they are listed.
var AutomaticGroups = []string{AutoGroup, BestGroup, BalancedGroup, FastGroup}

// IsAutomatic says whether id names an automatic group.
func IsAutomatic(id string) bool { return slices.Contains(AutomaticGroups, id) }

// autoTiers are group/auto's tiers when not customised.
var autoTiers = config.Tiers{Light: "group/" + FastGroup, Standard: "group/" + BalancedGroup, Heavy: "group/" + BestGroup}

// AutoTiers are group/auto's automatic tiers.
func AutoTiers() config.Tiers { return autoTiers }

// autoMax bounds an automatic group's models.
const autoMax = 8

// notChat are words in the names of models that do not chat: they are
// left out of the automatic groups.
var notChat = []string{"embed", "tts", "whisper", "dall-e", "image", "audio", "realtime", "moderation", "transcribe", "rerank", "search", "speech", "computer-use"}

// poolModels are the models the pool serves now, as refs
// ("provider/model"), in provider order: each provider with an account,
// its listed chat models.
func (g *Gateway) poolModels(ctx context.Context) []string {
	var out []string
	for _, p := range g.provs() {
		if len(p.Accounts()) == 0 {
			continue
		}
	models:
		for _, m := range p.Models(ctx) {
			low := strings.ToLower(m)
			for _, w := range notChat {
				if strings.Contains(low, w) {
					continue models
				}
			}
			out = append(out, p.ID()+"/"+m)
		}
	}
	return out
}

// modelOf is a ref's model ("claude/claude-opus-5-5" → "claude-opus-5-5").
func modelOf(ref string) string {
	if _, m, ok := strings.Cut(ref, "/"); ok {
		return m
	}
	return ref
}

// lightTier is the strength ranking's tier of the light models.
const lightTier = 20

// automatic computes the automatic groups from refs (poolModels); none
// when refs is empty.
func automatic(refs []string) map[string]config.Group {
	if len(refs) == 0 {
		return nil
	}
	byName := map[string][]string{}
	var names []string
	for _, r := range refs {
		m := modelOf(r)
		if _, ok := byName[m]; !ok {
			names = append(names, m)
		}
		byName[m] = append(byName[m], r)
	}
	strongest := slices.Clone(names)
	slices.SortStableFunc(strongest, func(a, b string) int {
		switch {
		case a == b:
			return 0
		case modelinfo.Stronger(a, b):
			return -1
		}
		return 1
	})
	top := modelinfo.Tier(strongest[0])
	var light, mid, high []string
	for _, m := range strongest {
		switch t := modelinfo.Tier(m); {
		case t <= lightTier:
			light = append(light, m)
		case t >= top:
			high = append(high, m)
		default:
			mid = append(mid, m)
		}
	}
	weakest := slices.Clone(strongest)
	slices.Reverse(weakest)
	fast := slices.Clone(light)
	for _, m := range weakest {
		if !slices.Contains(fast, m) {
			fast = append(fast, m)
		}
	}
	balanced := append(append(slices.Clone(mid), high...), light...)
	// Isolate ultra-scarce models (fable, mythos, astra) out of group/balanced
	// by default unless the pool literally has only scarce models.
	if nonScarce := slices.DeleteFunc(slices.Clone(balanced), modelinfo.IsScarce); len(nonScarce) > 0 {
		balanced = nonScarce
	}
	list := func(ms []string) []string {
		var out []string
		for _, m := range ms[:min(len(ms), autoMax)] {
			out = append(out, byName[m]...)
		}
		return out
	}
	t := autoTiers
	return map[string]config.Group{
		AutoGroup:     {ID: AutoGroup, Models: []string{}, Tiers: &t},
		BestGroup:     {ID: BestGroup, Models: list(strongest)},
		BalancedGroup: {ID: BalancedGroup, Models: list(balanced)},
		FastGroup:     {ID: FastGroup, Models: list(fast)},
	}
}

// configured is the group of id set in gateway.json (or at run time).
func (g *Gateway) configured(id string) (config.Group, bool) {
	g.gmu.RLock()
	defer g.gmu.RUnlock()
	gr, ok := g.groups[id]
	return gr, ok
}

// replaces says whether a configured group takes an automatic one's
// place whole (anything but a pin in front of the ranking).
func replaces(gr config.Group) bool { return !(gr.Auto && gr.Tiers == nil) }

// automaticGroup is automatic group id as routing uses it now: computed,
// with a pin in front; ok is false when the pool has no model.
func (g *Gateway) automaticGroup(id string) (config.Group, bool) {
	auto, ok := automatic(g.poolModels(context.Background()))[id]
	if !ok {
		return config.Group{}, false
	}
	if gr, ok := g.configured(id); ok {
		auto.Models = dedupe(append(slices.Clone(gr.Models), auto.Models...))
		auto.Strategy, auto.Fallback, auto.Auto = gr.Strategy, gr.Fallback, true
		auto.AllowScarce, auto.CrossVendor = gr.AllowScarce, gr.CrossVendor
	}
	return auto, true
}

// ranked says whether model routes through an automatic group's ranking
// (not customised away), whose seats go strongest model first.
func (g *Gateway) ranked(model string) bool {
	id, ok := strings.CutPrefix(g.unalias(model), "group/")
	if !ok || !IsAutomatic(id) || id == AutoGroup {
		return false
	}
	gr, ok := g.configured(id)
	return !ok || !replaces(gr)
}

// unalias follows aliases from model.
func (g *Gateway) unalias(model string) string {
	model = strings.TrimSuffix(model, "[1m]")
	for range 5 {
		a, ok := g.cfg.Aliases[model]
		if !ok {
			break
		}
		model = a
	}
	return model
}

// rankOf is each target's place in the ranking: the index of the first
// target of the same model, so one model's providers rank alike.
func rankOf(targets []Target) []int {
	out := make([]int, len(targets))
	for i, t := range targets {
		out[i] = i
		for j := range i {
			if targets[j].Model == t.Model {
				out[i] = out[j]
				break
			}
		}
	}
	return out
}

// bandRankOf groups targets of group/balanced into coarse strength bands
// (so equal-band main coding models like sol, neon, sonnet share one rank
// and compete by cost tier and harness affinity), while keeping any pinned
// prefix strictly ahead at rank 0.
func bandRankOf(targets []Target, pinnedCount int) []int {
	out := make([]int, len(targets))
	for i, t := range targets {
		if i < pinnedCount {
			out[i] = i
			continue
		}
		// Map strength band to rank order for balanced:
		// main coding (band 2) -> 1000, flagship (band 3) -> 2000,
		// general (band 1) -> 3000, light (band 0) -> 4000.
		switch modelinfo.Band(t.Model) {
		case 2:
			out[i] = 1000
		case 3:
			out[i] = 2000
		case 1:
			out[i] = 3000
		default:
			out[i] = 4000
		}
	}
	return out
}

// rankSeats puts seats in rank order, keeping the strategy's order
// within each rank.
func rankSeats(seats []seat, rank []int) []seat {
	out := slices.Clone(seats)
	slices.SortStableFunc(out, func(a, b seat) int { return rank[a.ti] - rank[b.ti] })
	return out
}

// fallbackLast puts the seats of a group's fallback after the members',
// keeping the order within each.
func fallbackLast(seats []seat, targets []Target) []seat {
	if !slices.ContainsFunc(targets, func(t Target) bool { return t.fallback }) {
		return seats
	}
	out := slices.Clone(seats)
	slices.SortStableFunc(out, func(a, b seat) int {
		x, y := 0, 0
		if targets[a.ti].fallback {
			x = 1
		}
		if targets[b.ti].fallback {
			y = 1
		}
		return x - y
	})
	return out
}

func dedupe(ss []string) []string {
	var out []string
	for _, s := range ss {
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// GroupStatus is a group as the app shows it.
type GroupStatus struct {
	config.Group
	// Automatic: one of the automatic groups; Customised: set by the
	// person (a pinned tier or model), which reset undoes.
	Automatic  bool `json:"automatic,omitempty"`
	Customised bool `json:"customised,omitempty"`
	// Picks are what the group serves first now: by tier (light,
	// standard, heavy) for a difficulty-routed group, else under "".
	Picks map[string]string `json:"picks,omitempty"`
	// TierFallback says, per tier, what serves it when it is not the
	// tier's own ref (one that serves nothing now).
	TierFallback map[string]string `json:"tier_fallback,omitempty"`
}

// groupStatus is every group: the automatic ones first, then the rest by id.
func (g *Gateway) groupStatus() []GroupStatus {
	var out []GroupStatus
	for _, gr := range g.groupList() {
		gs := GroupStatus{Group: gr, Automatic: IsAutomatic(gr.ID)}
		if gs.Automatic {
			_, gs.Customised = g.configured(gr.ID)
		}
		gs.Picks = map[string]string{}
		if gr.Tiers != nil {
			for _, t := range []string{TierLight, TierStandard, TierHeavy} {
				// What a request of this tier goes to, as the gateway routes it
				// (an empty tier is the group itself).
				_, ts, fb := g.tierRoute(context.Background(), gr, t)
				if len(ts) > 0 {
					gs.Picks[t] = ts[0].String()
				}
				if fb != nil {
					if gs.TierFallback == nil {
						gs.TierFallback = map[string]string{}
					}
					gs.TierFallback[t] = fallbackText(*fb)
				}
			}
		} else if ts := g.resolve(context.Background(), "group/"+gr.ID, 0); len(ts) > 0 {
			gs.Picks[""] = ts[0].String()
		}
		out = append(out, gs)
	}
	return out
}

// Plain words for the routing log (RouteEntry.Decision).

// groupWhat is what an automatic group picks, as a decision begins.
var groupWhat = map[string]string{BestGroup: "strongest available", FastGroup: "fastest available", BalancedGroup: "mid-strength"}

// strategyWhy is why the first account by a strategy was chosen.
var strategyWhy = map[string]string{
	"smart":  "its quota renews soonest",
	"auto":   "its quota renews soonest",
	"order":  "first in your order",
	"rotate": "its turn",
	"usage":  "least used",
	"pace":   "most quota left for the time to its reset",
}

// decide is the decision for seat s, the i-th of the plan, served on the
// tried-th try: in words, and as codes.
func (g *Gateway) decide(in *inbound, targets []Target, s seat, i, tried int, stuck, ranked bool) (string, *DecisionCode) {
	var why Code
	switch {
	case tried > 1:
		why = code(DecFailedBefore)
	case i == 0 && stuck:
		why = code(DecSticky)
	case i == 0:
		why = code(DecStrategy, g.orderFor(in.routeAs(), targets))
	default:
		why = code(DecOthersResting)
	}
	if ranked && s.t.Model != targets[0].Model {
		why = code(DecPassed, targets[0].Model)
	}
	dc := &DecisionCode{Group: strings.TrimPrefix(in.routeAs(), "group/"), Model: s.t.Model, Account: s.a.Label, Why: why}
	return decision(in.tier, in.tierWhy, dc), dc
}

// decision says in plain words why a request through an automatic group
// went where it went: "heavy: effort high, long prompt → claude-opus-5-5
// on Max, its quota renews soonest".
func decision(tier, tierWhy string, dc *DecisionCode) string {
	var b strings.Builder
	switch {
	case tier != "":
		b.WriteString(tier)
		if tierWhy != "" {
			b.WriteString(": " + tierWhy)
		}
	case groupWhat[dc.Group] != "":
		b.WriteString(groupWhat[dc.Group])
	default:
		b.WriteString("group/" + dc.Group)
	}
	b.WriteString(" → " + dc.Model)
	if dc.Account != "" {
		b.WriteString(" on " + dc.Account)
	}
	switch w := dc.Why; w.Code {
	case DecPassed:
		b.WriteString(", " + w.arg(0) + " was used up or failing")
	case DecFailedBefore:
		b.WriteString(", the ones before it failed")
	case DecSticky:
		b.WriteString(", same account as last time, its prompt cache is there")
	case DecStrategy:
		if s := strategyWhy[w.arg(0)]; s != "" {
			b.WriteString(", " + s)
		}
	case DecOthersResting:
		b.WriteString(", the others were resting or used up")
	}
	return b.String()
}
