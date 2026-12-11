package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
)

// multiVendorCfg builds a realistic heterogeneous pool with:
//   - claude: fable-5-2 (scarce), opus-5-5, sonnet-5-5, haiku-5-5
//   - codex:  gpt-6.2-astra (scarce), gpt-6.2-sol, gpt-6-luna
//   - antigravity: gemini-4-neon, gemini-4-flash
func multiVendorCfg(t *testing.T, down *sync.Map) *config.Config {
	t.Helper()
	if down == nil {
		down = &sync.Map{}
	}
	up := httptest.NewServer(downEcho(down))
	t.Cleanup(up.Close)
	return &config.Config{
		Discover: new(bool),
		Providers: []config.Provider{
			{ID: "claude", Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"key-claude"},
				Models: []string{"claude-fable-5-2", "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5"}},
			{ID: "codex", Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"key-codex"},
				Models: []string{"gpt-6.2-astra", "gpt-6.2-sol", "gpt-6-luna"}},
			{ID: "antigravity", Kind: "openai-chat", BaseURL: up.URL, Keys: []string{"key-agy"},
				Models: []string{"gemini-4-neon", "gemini-4-flash"}},
		},
	}
}

// TestPromptCacheStrongStickiness verifies:
//  1. A session on group/auto locks to its turn-1 (model, account) and does
//     NOT flip mid-session when turn 2 grows heavy ("refactor architecture").
//  2. Stateless housekeeping requests (title, summary, compaction) with the
//     same session ID route to TierLight WITHOUT overwriting the session's
//     sticky seat, so turn 3 stays on turn 1's model.
//  3. Even in group/best, ranking NEVER overrides an active sticky seat once
//     a previously-down stronger model comes back online.
//  4. Stickiness still yields when the sticky account is spent or resting.
func TestPromptCacheStrongStickiness(t *testing.T) {
	down := &sync.Map{}
	cfg := vendors(t, down)
	on := true
	cfg.Sticky = &on
	g, gw := newGateway(t, cfg)

	sess := map[string]string{"x-paddock-session": "s_cache"}
	// Turn 1: standard ask -> lands on mid/claude-sonnet-5.
	if got := ask(t, gw.URL, "group/auto", sess, `[{"role":"user","content":"`+standardAsk+`"}]`); got != "key-mid" {
		t.Fatalf("turn 1: got %s, want key-mid", got)
	}
	// Turn 2: heavy prompt on the SAME session -> MUST stay locked on key-mid!
	heavyMsgs := `[{"role":"user","content":"Refactor the scheduler architecture and explain why it deadlocks. ` + strings.Repeat("Context line. ", 150) + `"}]`
	if got := ask(t, gw.URL, "group/auto", sess, heavyMsgs); got != "key-mid" {
		t.Fatalf("turn 2 heavy must stay sticky on key-mid for prompt cache, got %s", got)
	}
	if e := g.Routes()[0]; e.Why != WhySticky || e.Upstream != "claude-sonnet-5" {
		t.Fatalf("turn 2 route entry: %+v", e)
	}
	// Housekeeping request on the SAME session -> MUST split to small/haiku
	// WITHOUT overwriting the session's sticky seat!
	bgMsgs := `[{"role":"user","content":"Extract a 2-3 word title for this conversation."}]`
	if got := ask(t, gw.URL, "group/auto", sess, bgMsgs); got != "key-small" {
		t.Fatalf("background title request: got %s, want key-small", got)
	}
	// Turn 3: normal turn on the SAME session -> MUST still hit key-mid!
	if got := ask(t, gw.URL, "group/auto", sess, heavyMsgs); got != "key-mid" {
		t.Fatalf("turn 3 after background request must stay on key-mid, got %s", got)
	}
	// Exhaust key-mid: stickiness MUST yield cleanly to another account.
	g.provider("mid").Accounts()[0].State.SetWindow("5h", pool.Window{Kind: pool.Kind5h, UsedPercent: 100, ResetAt: pool.Now().Add(time.Hour)})
	if got := ask(t, gw.URL, "group/auto", sess, heavyMsgs); got != "key-big" {
		t.Fatalf("after mid exhausted, heavy should move to key-big, got %s", got)
	}

	// Verify ranking never beats stickiness on group/best either:
	// Start session s_best while big is down -> lands on mid.
	g.provider("mid").Accounts()[0].State.SetWindow("5h", pool.Window{Kind: pool.Kind5h, UsedPercent: 10, ResetAt: pool.Now().Add(time.Hour)})
	down.Store("key-big", true)
	sessBest := map[string]string{"x-paddock-session": "s_best"}
	if got := ask(t, gw.URL, "group/best", sessBest, hi); got != "key-mid" {
		t.Fatalf("best while big down: got %s, want key-mid", got)
	}
	// Big recovers (clear failure and cooldown): s_best MUST stay on mid!
	down.Delete("key-big")
	g.provider("big").Accounts()[0].State.Succeed()
	if got := ask(t, gw.URL, "group/best", sessBest, hi); got != "key-mid" {
		t.Fatalf("after big recovered, s_best must stay sticky on key-mid, got %s", got)
	}
}

// TestScarceModelIsolation verifies that ultra-scarce models (fable, astra)
// are NEVER silently chosen by group/auto or group/balanced, while group/best
// and explicit allow_scarce opt-in still reach them.
func TestScarceModelIsolation(t *testing.T) {
	cfg := multiVendorCfg(t, nil)
	g, gw := newGateway(t, cfg)

	heavyMsgs := `[{"role":"user","content":"Refactor the scheduler architecture and explain why it deadlocks. ` + strings.Repeat("Context line. ", 150) + `"}]`

	// Claude hitting group/auto heavy: MUST pick claude-opus-5-5, NEVER claude-fable-5-2!
	ask(t, gw.URL, "group/auto", map[string]string{"x-paddock-agent": "claude"}, heavyMsgs)
	if got := g.Routes()[0].Upstream; got != "claude-opus-5-5" {
		t.Fatalf("claude group/auto heavy: got %q, want claude-opus-5-5 (must not pick fable)", got)
	}
	// Codex hitting group/auto heavy: MUST pick native gpt-6.2-sol, NEVER fable or astra!
	ask(t, gw.URL, "group/auto", map[string]string{"x-paddock-agent": "codex"}, heavyMsgs)
	if got := g.Routes()[0].Upstream; got != "gpt-6.2-sol" {
		t.Fatalf("codex group/auto heavy: got %q, want gpt-6.2-sol (native & non-scarce)", got)
	}
	// group/balanced: NEVER picks fable or astra.
	ask(t, gw.URL, "group/balanced", map[string]string{"x-paddock-agent": "claude"}, hi)
	if got := g.Routes()[0].Upstream; got != "claude-sonnet-5-5" {
		t.Fatalf("claude group/balanced: got %q, want claude-sonnet-5-5", got)
	}
	// Explicit group/best DOES pick fable (strongest available).
	ask(t, gw.URL, "group/best", map[string]string{"x-paddock-agent": "claude"}, hi)
	if got := g.Routes()[0].Upstream; got != "claude-fable-5-2" {
		t.Fatalf("explicit group/best: got %q, want claude-fable-5-2", got)
	}
	// Direct model selection DOES reach fable.
	ask(t, gw.URL, "claude/claude-fable-5-2", nil, hi)
	if got := g.Routes()[0].Upstream; got != "claude-fable-5-2" {
		t.Fatalf("direct fable: got %q, want claude-fable-5-2", got)
	}
}

// TestHarnessAffinityAndFailover verifies Codex -> sol, Claude -> sonnet,
// Antigravity -> neon by default, with automatic cross-vendor failover when
// the native provider is unavailable.
func TestHarnessAffinityAndFailover(t *testing.T) {
	down := &sync.Map{}
	cfg := multiVendorCfg(t, down)
	g, gw := newGateway(t, cfg)

	cases := []struct {
		agent    string
		wantProv string
		wantMod  string
	}{
		{"codex", "codex", "gpt-6.2-sol"},
		{"claude", "claude", "claude-sonnet-5-5"},
		{"antigravity", "antigravity", "gemini-4-neon"},
	}
	for _, c := range cases {
		ask(t, gw.URL, "group/balanced", map[string]string{"x-paddock-agent": c.agent}, hi)
		e := g.Routes()[0]
		if e.Provider != c.wantProv || e.Upstream != c.wantMod {
			t.Errorf("harness %s on group/balanced: got %s/%s, want %s/%s", c.agent, e.Provider, e.Upstream, c.wantProv, c.wantMod)
		}
	}

	// Native Codex down -> automatically falls over to a healthy cross-vendor model.
	down.Store("key-codex", true)
	ask(t, gw.URL, "group/balanced", map[string]string{"x-paddock-agent": "codex"}, hi)
	if e := g.Routes()[0]; e.Status != 200 || e.Provider == "codex" {
		t.Fatalf("codex failover when native down: got %+v", e)
	}
}

// TestPoolSummaryAndLivePreview verifies GET /paddock/pool/summary and
// POST /paddock/route/try with harness + cost_tier + idle_expiring signals.
func TestPoolSummaryAndLivePreview(t *testing.T) {
	now := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	oldNow := pool.Now
	pool.Now = func() time.Time { return now }
	defer func() { pool.Now = oldNow }()

	cfg := multiVendorCfg(t, nil)
	g, gw := newGateway(t, cfg)

	// Mark codex account as having expiring 5h quota (70% remaining, resets in 2h).
	g.provider("codex").Accounts()[0].State.SetWindow("5h", pool.Window{Kind: pool.Kind5h, UsedPercent: 30, ResetAt: now.Add(2 * time.Hour)})
	// Mark claude account as long-window protected (88% weekly used).
	g.provider("claude").Accounts()[0].State.SetWindow("week", pool.Window{Kind: pool.KindWeek, UsedPercent: 88, ResetAt: now.Add(3 * 24 * time.Hour)})
	g.provider("claude").Accounts()[0].State.SetWindow("5h", pool.Window{Kind: pool.Kind5h, UsedPercent: 10, ResetAt: now.Add(2 * time.Hour)})

	// 1. Pool summary endpoint
	code, body := do(t, "GET", gw.URL+"/paddock/pool/summary", "")
	if code != 200 {
		t.Fatalf("summary: %d %s", code, body)
	}
	var sum PoolSummary
	if err := json.Unmarshal([]byte(body), &sum); err != nil {
		t.Fatal(err)
	}
	if rec := sum.Harnesses[HarnessCodex]; rec.Provider != "codex" || rec.Model != "gpt-6.2-sol" {
		t.Errorf("codex rec: %+v", rec)
	}
	if rec := sum.Harnesses[HarnessClaude]; rec.Provider != "claude" || rec.Model != "claude-sonnet-5-5" {
		t.Errorf("claude rec: %+v", rec)
	}
	if rec := sum.Harnesses[HarnessGemini]; rec.Provider != "antigravity" || rec.Model != "gemini-4-neon" {
		t.Errorf("gemini rec: %+v", rec)
	}
	// Only codex should be in IdleExpiring (claude is long-window protected, antigravity has no reset time).
	if len(sum.IdleExpiring) != 1 || sum.IdleExpiring[0].Provider != "codex" {
		t.Errorf("idle_expiring: %+v, want only codex", sum.IdleExpiring)
	}

	// 2. AccountStatus carries cost tier & protection metadata.
	st := g.Snapshot()
	foundProtected := false
	for _, ps := range st.Providers {
		if ps.ID == "claude" && len(ps.Accounts) > 0 && ps.Accounts[0].LongWindowProtected {
			foundProtected = true
		}
	}
	if !foundProtected {
		t.Errorf("expected claude account to report LongWindowProtected=true in Status")
	}

	// 3. POST /paddock/route/try with harness="codex" previews native gpt-6.2-sol with cost_tier.
	code, body = do(t, "POST", gw.URL+"/paddock/route/try", `{"model":"group/balanced","harness":"codex","shape":"tools"}`)
	if code != 200 {
		t.Fatalf("try: %d %s", code, body)
	}
	var tr TryResult
	if err := json.Unmarshal([]byte(body), &tr); err != nil {
		t.Fatal(err)
	}
	if len(tr.Seats) == 0 || tr.Seats[0].Model != "gpt-6.2-sol" || !tr.Seats[0].NativeHarness || tr.Seats[0].CostTier != string(pool.CostExpiringSub) {
		t.Errorf("try preview for codex: %+v", tr.Seats)
	}
}
