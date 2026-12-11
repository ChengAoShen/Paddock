package pool

import (
	"testing"
	"time"
)

type costAcct struct {
	name string
	st   State
	bill BillingInfo
	load int
	grp  int
}

func (a *costAcct) PoolState() *State    { return &a.st }
func (a *costAcct) Billing() BillingInfo { return a.bill }
func (a *costAcct) Load() int            { return a.load }
func (a *costAcct) Group() int           { return a.grp }

func costNames(as []*costAcct) string {
	s := ""
	for _, a := range as {
		s += a.name
	}
	return s
}

// TestFourTierCostLadder verifies the strict ordering under smart:
// expiring_sub (verified ResetAt <= 24h, scored by remaining%/hours)
// → regular_sub (long reset or degraded unknown reset)
// → payg_credits (PAYG API or subscription running on overflow Credits)
// → local (Ollama / LM Studio).
func TestFourTierCostLadder(t *testing.T) {
	now := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC) // 15:00 Beijing (peak)
	oldNow := Now
	Now = func() time.Time { return now }
	defer func() { Now = oldNow }()

	local := &costAcct{name: "L", bill: BillingInfo{Kind: BillingLocal}}
	payg := &costAcct{name: "P", bill: BillingInfo{Kind: BillingPayg}}
	credits := &costAcct{name: "C", bill: BillingInfo{Kind: BillingPlan}}
	credits.st.SetCredits(Credits{On: true, Balance: 50, Told: true})
	credits.st.SetWindow("5h", Window{Kind: Kind5h, UsedPercent: 100, ResetAt: now.Add(time.Hour)})

	// Periodic sub WITHOUT verified ResetAt: MUST degrade to regular_sub,
	// never falsely outrank a verified expiring_sub.
	degraded := &costAcct{name: "D", bill: BillingInfo{Kind: BillingPlan}}
	degraded.st.SetWindow("5h", Window{Kind: Kind5h, UsedPercent: 10}) // ResetAt is zero!

	// Periodic sub with 5-day reset (> 24h): regular_sub (but scored > degraded).
	longSub := &costAcct{name: "W", bill: BillingInfo{Kind: BillingPlan}}
	longSub.st.SetWindow("week", Window{Kind: KindWeek, UsedPercent: 20, ResetAt: now.Add(5 * 24 * time.Hour)})

	// Two verified expiring subs: E1 has 60% left in 1h (60%/h), E2 has 80% left in 4h (20%/h).
	exp1 := &costAcct{name: "1", bill: BillingInfo{Kind: BillingPlan}}
	exp1.st.SetWindow("5h", Window{Kind: Kind5h, UsedPercent: 40, ResetAt: now.Add(time.Hour)})
	exp2 := &costAcct{name: "2", bill: BillingInfo{Kind: BillingPlan}}
	exp2.st.SetWindow("5h", Window{Kind: Kind5h, UsedPercent: 20, ResetAt: now.Add(4 * time.Hour)})

	// Verify classification invariants directly.
	if c := ClassifyAccount(&degraded.st, degraded.bill, "", now); c.Tier != CostRegularSub || c.IdleExpiring || c.Score != 0 {
		t.Fatalf("degraded sub without ResetAt: %+v", c)
	}
	if c := ClassifyAccount(&credits.st, credits.bill, "", now); c.Tier != CostPaygCredits {
		t.Fatalf("overflow credits tier: %+v", c)
	}
	if c := ClassifyAccount(&exp1.st, exp1.bill, "", now); c.Tier != CostExpiringSub || !c.IdleExpiring {
		t.Fatalf("exp1: %+v", c)
	}
	if c := ClassifyAccount(&local.st, local.bill, "", now); c.Tier != CostLocal {
		t.Fatalf("local: %+v", c)
	}

	// Put them in reverse config order to prove the ladder orders them.
	cands := []*costAcct{local, payg, credits, degraded, longSub, exp2, exp1}
	got := costNames(OrderWithOptions(Smart, cands, now, 0, OrderOptions{}))
	want := "12WDPC" + "L"
	if got != want {
		t.Fatalf("smart 4-tier ladder: got %q, want %q", got, want)
	}
	// Ordered strictly respects config order, ignoring cost tiers.
	if gotOrd := costNames(OrderWithOptions(Ordered, cands, now, 0, OrderOptions{})); gotOrd != "LPCDW21" {
		t.Fatalf("order: got %q, want LPCDW21", gotOrd)
	}
}

// TestLongWindowProtectionGuard verifies that an account with weekly >= 85%
// used is routed around for light/routine requests, while remaining eligible
// for heavy/explicit requests and never deadlocking when it's the only option.
func TestLongWindowProtectionGuard(t *testing.T) {
	now := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	oldNow := Now
	Now = func() time.Time { return now }
	defer func() { Now = oldNow }()

	// A has 5h resetting in 30m (effective 12% / 0.5h = 24%/h urgency), BUT weekly window is at 88% (>= 85%).
	a := &costAcct{name: "A", bill: BillingInfo{Kind: BillingPlan}}
	a.st.SetWindow("5h", Window{Kind: Kind5h, UsedPercent: 10, ResetAt: now.Add(30 * time.Minute)})
	a.st.SetWindow("week", Window{Kind: KindWeek, UsedPercent: 88, ResetAt: now.Add(4 * 24 * time.Hour)})

	// B has 5h resetting later (lower urgency), weekly at 40% (healthy).
	b := &costAcct{name: "B", bill: BillingInfo{Kind: BillingPlan}}
	b.st.SetWindow("5h", Window{Kind: Kind5h, UsedPercent: 20, ResetAt: now.Add(4 * time.Hour)})
	b.st.SetWindow("week", Window{Kind: KindWeek, UsedPercent: 40, ResetAt: now.Add(4 * 24 * time.Hour)})

	if c := ClassifyAccount(&a.st, a.bill, "", now); !c.LongWindowProtected || c.IdleExpiring {
		t.Fatalf("A should be long-window protected and not idle-expiring: %+v", c)
	}

	// Light/routine work MUST route around A to B.
	if got := costNames(OrderWithOptions(Smart, []*costAcct{a, b}, now, 0, OrderOptions{LightOrRoutine: true})); got != "BA" {
		t.Fatalf("routine traffic: got %q, want BA", got)
	}
	// Heavy/explicit work may still use A first.
	if got := costNames(OrderWithOptions(Smart, []*costAcct{a, b}, now, 0, OrderOptions{LightOrRoutine: false})); got != "AB" {
		t.Fatalf("heavy traffic: got %q, want AB", got)
	}
	// When A is the only candidate, routine work still succeeds (no deadlock).
	if got := costNames(OrderWithOptions(Smart, []*costAcct{a}, now, 0, OrderOptions{LightOrRoutine: true})); got != "A" {
		t.Fatalf("only candidate: got %q, want A", got)
	}
}

// TestOffPeakDiscountSchedules verifies Beijing-time off-peak multipliers from
// docs/QUOTAS.md boost discounted accounts within their cost tier.
func TestOffPeakDiscountSchedules(t *testing.T) {
	// 2026-12-11 is Friday. 08:00 UTC = 16:00 Beijing (peak for Zhipu 14-18 & DeepSeek 14-18).
	peak := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	// 2026-12-11 15:00 UTC = 23:00 Beijing (off-peak for Zhipu, Bailian token-plan, DeepSeek).
	night := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	// 2026-12-12 is Saturday. 08:00 UTC = 16:00 Beijing (weekend off-peak for Zhipu & DeepSeek).
	weekend := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)

	if m, off, _ := DiscountMultiplier("zhipu", "coding", peak); m != 1.0 || off {
		t.Errorf("zhipu peak: m=%v off=%v", m, off)
	}
	if m, off, _ := DiscountMultiplier("zhipu", "coding", night); m != 0.5 || !off {
		t.Errorf("zhipu night: m=%v off=%v", m, off)
	}
	if m, off, _ := DiscountMultiplier("zhipu", "coding", weekend); m != 0.5 || !off {
		t.Errorf("zhipu weekend: m=%v off=%v", m, off)
	}
	if m, off, _ := DiscountMultiplier("bailian", "token-plan", night); m != 0.5 || !off {
		t.Errorf("bailian night: m=%v off=%v", m, off)
	}
	if m, off, _ := DiscountMultiplier("deepseek", "api", night); m != 0.5 || !off {
		t.Errorf("deepseek night: m=%v off=%v", m, off)
	}
	if m, _, _ := DiscountMultiplier("stepfun", "plan-cn", peak); m != 2.0 {
		t.Errorf("stepfun peak: m=%v, want 2.0", m)
	}

	// Within regular_sub (no ResetAt), off-peak Zhipu Coding Plan beats normal plan.
	oldNow := Now
	Now = func() time.Time { return night }
	defer func() { Now = oldNow }()
	plain := &costAcct{name: "R", bill: BillingInfo{Kind: BillingPlan}}
	zhipu := &costAcct{name: "Z", bill: BillingInfo{Kind: BillingPlan, Preset: "zhipu", Plan: "coding"}}
	if got := costNames(OrderWithOptions(Smart, []*costAcct{plain, zhipu}, night, 0, OrderOptions{})); got != "ZR" {
		t.Fatalf("off-peak sub preference: got %q, want ZR", got)
	}
	// Off-peak PAYG (DeepSeek) beats regular PAYG, but NEVER beats a healthy subscription.
	ds := &costAcct{name: "D", bill: BillingInfo{Kind: BillingPayg, Preset: "deepseek", Plan: "api"}}
	api := &costAcct{name: "A", bill: BillingInfo{Kind: BillingPayg}}
	if got := costNames(OrderWithOptions(Smart, []*costAcct{api, ds, plain}, night, 0, OrderOptions{})); got != "RDA" {
		t.Fatalf("off-peak payg vs sub: got %q, want RDA", got)
	}
}

// TestLowThresholdConcurrencySpread verifies LoadStep == 2 spreads concurrent
// sessions across equal-tier accounts, while never pulling an overflow-credits
// account ahead of a healthy periodic subscription.
func TestLowThresholdConcurrencySpread(t *testing.T) {
	if LoadStep != 2 {
		t.Fatalf("LoadStep = %d, want 2", LoadStep)
	}
	now := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	oldNow := Now
	Now = func() time.Time { return now }
	defer func() { Now = oldNow }()

	a := &costAcct{name: "A", bill: BillingInfo{Kind: BillingPlan}, load: 2, grp: 0}
	a.st.SetWindow("5h", Window{Kind: Kind5h, UsedPercent: 10, ResetAt: now.Add(time.Hour)})
	b := &costAcct{name: "B", bill: BillingInfo{Kind: BillingPlan}, load: 0, grp: 0}
	b.st.SetWindow("5h", Window{Kind: Kind5h, UsedPercent: 20, ResetAt: now.Add(2 * time.Hour)})
	if got := costNames(OrderWithOptions(Smart, []*costAcct{a, b}, now, 0, OrderOptions{})); got != "BA" {
		t.Fatalf("spread at LoadStep=2: got %q, want BA", got)
	}

	// Overflow-credits account with load=0 must NOT jump ahead of healthy sub A with load=2.
	c := &costAcct{name: "C", bill: BillingInfo{Kind: BillingPlan}, load: 0, grp: 0}
	c.st.SetCredits(Credits{On: true, Balance: 50, Told: true})
	c.st.SetWindow("5h", Window{Kind: Kind5h, UsedPercent: 100, ResetAt: now.Add(time.Hour)})
	if got := costNames(OrderWithOptions(Smart, []*costAcct{a, c}, now, 0, OrderOptions{})); got != "AC" {
		t.Fatalf("spread must not promote overflow credits ahead of healthy sub: got %q, want AC", got)
	}
}
