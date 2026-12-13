package client

import (
	"strings"
	"time"
)

// The sample workspace's routing: the automatic groups as the gateway
// computes them from the sample's accounts, a few custom groups, and a
// believable day of traffic for the Routing page's flow.

// mockModelIDs are the models the sample's gateway lists.
var mockModelIDs = []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "gpt-6.2-sol", "gpt-6-luna",
	"gemini-3.1-pro", "glm-5.3", "kimi-k3", "MiniMax-M3", "deepseek-v4-pro", "qwen3-coder:30b", "hunyuan-t1"}

func mockGroups() []Group {
	return []Group{
		{ID: "auto", Models: []string{}, Automatic: true, Tiers: &Tiers{Light: "group/fast", Standard: "group/balanced", Heavy: "group/best"},
			Picks: map[string]string{"light": "claude/claude-haiku-5-5", "standard": "codex/gpt-6.2-sol", "heavy": "claude/claude-opus-5-5"}},
		{ID: "best", Automatic: true, Models: []string{"claude/claude-opus-5-5", "codex/gpt-6.2-sol", "claude/claude-sonnet-5-5", "kimi-code/kimi-k3", "zhipu-coding/glm-5.3"},
			Picks: map[string]string{"": "claude/claude-opus-5-5"}},
		{ID: "balanced", Automatic: true, Models: []string{"codex/gpt-6.2-sol", "claude/claude-sonnet-5-5", "kimi-code/kimi-k3", "zhipu-coding/glm-5.3", "claude/claude-opus-5-5"},
			Picks: map[string]string{"": "codex/gpt-6.2-sol"}},
		{ID: "fast", Automatic: true, Models: []string{"claude/claude-haiku-5-5", "codex/gpt-6-luna", "deepseek/deepseek-v4-pro", "minimax/MiniMax-M3"},
			Picks: map[string]string{"": "claude/claude-haiku-5-5"}},
		{ID: "coding", Strategy: "smart", Models: []string{"codex/gpt-6.2-sol", "claude/claude-sonnet-5-5", "zhipu-coding/glm-5.3", "minimax/MiniMax-M3"},
			SwitchBelow: 10, DefaultFor: []string{"lead"}},
		{ID: "cheap", Strategy: "pace", Models: []string{"deepseek/deepseek-v4-pro", "minimax/MiniMax-M3", "hunyuan/hunyuan-t1", "ollama/qwen3-coder:30b"}},
		{ID: "review", Models: []string{}, Tiers: &Tiers{Light: "claude/claude-haiku-5-5", Heavy: "claude/claude-opus-5-5"},
			Picks: map[string]string{"light": "claude/claude-haiku-5-5", "standard": "claude/claude-opus-5-5", "heavy": "claude/claude-opus-5-5"}},
		{ID: "vision", Strategy: "order", Models: []string{"codex/gpt-5.1", "claude/claude-sonnet-5-5", "zhipu-coding/glm-4.5v"}},
		{ID: "long-context", Strategy: "usage", Models: []string{"kimi-code/kimi-k3", "claude/claude-sonnet-5-5", "deepseek/deepseek-v4-pro"}, Fallback: "group/cheap"},
	}
}

// mockPath is one path of the sample's traffic, perHour requests an hour.
type mockPath struct {
	session, model, group, tier, provider, upstream, account, label, icon string
	refused                                                               string // the refusal's reason: the account passed it on
	perHour                                                               int
	tokens                                                                int64
	usd                                                                   float64 // per request
	why                                                                   string
	// sig and dec: the tier's signals and the decision's why, as codes
	sig []ReasonCode
	dec ReasonCode
}

var mockPaths = []mockPath{
	{session: "a-lead", model: "claude-opus-5-5", provider: "claude", upstream: "claude-opus-5-5", account: "max", label: "Claude Max", icon: "claude", perHour: 46, tokens: 42_000, usd: 0.21, why: "session sticky (prompt cache)"},
	{session: "a-tests", model: "group/auto", group: "auto", tier: "light", provider: "claude", upstream: "claude-haiku-5-5", account: "max", label: "Claude Max", icon: "claude", perHour: 30, tokens: 9_000, usd: 0.01,
		why: `light: short prompt, "rename" → claude-haiku-5-5 on Claude Max, its quota renews soonest`,
		sig: []ReasonCode{{Code: "short_prompt"}, {Code: "light_word", Args: []string{"rename"}}}, dec: ReasonCode{Code: "strategy", Args: []string{"smart"}}},
	{session: "a-tests", model: "group/auto", group: "auto", tier: "heavy", provider: "claude", upstream: "claude-opus-5-5", account: "max", label: "Claude Max", icon: "claude", perHour: 14, tokens: 61_000, usd: 0.38,
		why: `heavy: effort high, 64k-token context, "refactor" → claude-opus-5-5 on Claude Max, its quota renews soonest`,
		sig: []ReasonCode{{Code: "effort", Args: []string{"high"}}, {Code: "context", Args: []string{"64"}}, {Code: "heavy_words", Args: []string{"refactor"}}},
		dec: ReasonCode{Code: "strategy", Args: []string{"smart"}}},
	{session: "a-docs", model: "group/auto", group: "auto", tier: "standard", provider: "codex", upstream: "gpt-6.2-sol", account: "pro", label: "ChatGPT Pro", icon: "openai", perHour: 22, tokens: 24_000, usd: 0.09,
		why: "standard: long prompt → gpt-6.2-sol on ChatGPT Pro, its quota renews soonest",
		sig: []ReasonCode{{Code: "long_prompt"}}, dec: ReasonCode{Code: "strategy", Args: []string{"smart"}}},
	{session: "a-ci", model: "group/auto", group: "auto", tier: "light", provider: "deepseek", upstream: "deepseek-v4-pro", account: "api", label: "DeepSeek API", icon: "deepseek", perHour: 18, tokens: 7_000, usd: 0.004,
		why: "light: background request (generate a concise) → deepseek-v4-pro on DeepSeek API, claude-haiku-5-5 was used up or failing",
		sig: []ReasonCode{{Code: "background", Args: []string{"generate a concise"}}}, dec: ReasonCode{Code: "passed", Args: []string{"claude-haiku-5-5"}}},
	{session: "a-backend", model: "group/coding", group: "coding", provider: "codex", upstream: "gpt-6.2-sol", account: "pro", label: "ChatGPT Pro", icon: "openai", perHour: 40, tokens: 31_000, usd: 0.12, why: "first by smart"},
	{session: "a-backend", model: "group/coding", group: "coding", provider: "codex", upstream: "gpt-6.2-sol", account: "pro", label: "ChatGPT Pro", icon: "openai", refused: "rate limited", perHour: 3},
	{session: "a-backend", model: "group/coding", group: "coding", provider: "zhipu-coding", upstream: "glm-5.3", account: "coding", label: "GLM Coding Plan", icon: "zhipu", perHour: 12, tokens: 28_000, usd: 0.02, why: "failover: 1 earlier tries failed"},
	{session: "a-flaky", model: "gpt-6.2-sol", provider: "codex", upstream: "gpt-6.2-sol", account: "pro", label: "ChatGPT Pro", icon: "openai", perHour: 15, tokens: 19_000, usd: 0.07, why: "first by smart"},
	{session: "a-review", model: "group/cheap", group: "cheap", provider: "deepseek", upstream: "deepseek-v4-pro", account: "api", label: "DeepSeek API", icon: "deepseek", perHour: 20, tokens: 16_000, usd: 0.008, why: "first by pace"},
	{session: "a-review", model: "group/cheap", group: "cheap", provider: "minimax", upstream: "MiniMax-M3", account: "token-plan", label: "MiniMax Token Plan", icon: "minimax", perHour: 8, tokens: 14_000, usd: 0.006, why: "first by pace"},
	{session: "a-pv-claude", model: "group/best", group: "best", provider: "claude", upstream: "claude-opus-5-5", account: "max", label: "Claude Max", icon: "claude", perHour: 10, tokens: 38_000, usd: 0.19,
		why: "strongest available → claude-opus-5-5 on Claude Max, same account as last time, its prompt cache is there",
		dec: ReasonCode{Code: "sticky"}},
	{session: "a-pv-kimi", model: "group/long-context", group: "long-context", provider: "kimi-code", upstream: "kimi-k3", account: "code", label: "Kimi Code", icon: "kimi", refused: "used up", perHour: 6},
	{session: "a-pv-kimi", model: "group/long-context", group: "long-context", provider: "claude", upstream: "claude-sonnet-5-5", account: "max", label: "Claude Max", icon: "claude", perHour: 6, tokens: 88_000, usd: 0.27, why: "failover: 1 earlier tries failed"},
}

// mockFlow is the sample's traffic counted as the gateway counts it.
func mockFlow(now time.Time) *Flow {
	f := &Flow{Now: now, Windows: map[string][]FlowEdge{}}
	for _, win := range []struct {
		name  string
		scale float64
	}{{"5m", 1.0 / 12}, {"1h", 1}, {"today", 7.5}} {
		var edges []FlowEdge
		for i, p := range mockPaths {
			n := int(float64(p.perHour)*win.scale + 0.5)
			if win.name == "5m" && n == 0 && i%3 == 0 {
				n = 1
			}
			if n == 0 {
				continue
			}
			e := FlowEdge{Session: p.session, Model: p.model, Group: p.group, Tier: p.tier, Provider: p.provider, Upstream: p.upstream,
				AccountID: p.account, Account: p.label, Requests: n, Last: now.Add(-time.Duration(i*7) * time.Second)}
			if p.refused != "" {
				e.Refused, e.Reason, e.Status = true, p.refused, 429
			} else {
				e.InputTokens, e.OutputTokens, e.CostUSD = int64(n)*p.tokens*95/100, int64(n)*p.tokens*5/100, float64(n)*p.usd
			}
			edges = append(edges, e)
		}
		f.Windows[win.name] = edges
	}
	return f
}

// mockRouteLog is the sample's recent requests, newest first.
func mockRouteLog(now time.Time) []RouteEntry {
	var out []RouteEntry
	at := now.Add(-3 * time.Second)
	for round := 0; round < 3; round++ {
		for i, p := range mockPaths {
			if p.refused != "" {
				continue
			}
			model := p.model
			if p.upstream != p.model {
				model += " → " + p.upstream
			}
			e := RouteEntry{Time: at.UTC().Truncate(time.Second), Model: model, Group: p.group, Account: mockProviderName(p.provider) + " · " + p.label, Icon: p.icon,
				Reason: p.why, Status: 200, Latency: 700 + (i*370+round*130)%2600, Tier: p.tier, Session: p.session, Provider: p.provider,
				Upstream: p.upstream, AccountID: p.account, Tokens: p.tokens, CostUSD: p.usd}
			e.ReasonCodes = mockReasonCodes(p.why)
			if len(p.why) > 0 && (p.group == "auto" || p.group == "best") {
				e.Decision, e.Reason = p.why, "first by smart"
				e.ReasonCodes = []ReasonCode{{Code: "first_by", Args: []string{"smart"}}}
				dg := p.group
				if p.tier != "" {
					e.TierReason, _, _ = strings.Cut(strings.TrimPrefix(p.why, p.tier+": "), " → ")
					e.TierCodes = p.sig
					dg = map[string]string{"light": "fast", "standard": "balanced", "heavy": "best"}[p.tier]
				}
				e.DecisionCode = &DecisionCode{Group: dg, Model: p.upstream, Account: p.label, Why: p.dec}
			}
			out = append(out, e)
			at = at.Add(-time.Duration(5+i%4*6) * time.Second)
		}
	}
	return out
}

// mockReasonCodes are the codes the gateway sends beside a reason of
// its own.
func mockReasonCodes(why string) []ReasonCode {
	if by, ok := strings.CutPrefix(why, "first by "); ok {
		return []ReasonCode{{Code: "first_by", Args: []string{by}}}
	}
	switch why {
	case "session sticky (prompt cache)":
		return []ReasonCode{{Code: "sticky"}}
	case "failover: 1 earlier tries failed":
		return []ReasonCode{{Code: "failover", Args: []string{"1"}}}
	}
	return nil
}

func mockProviderName(id string) string {
	if id == "zhipu-coding" {
		return "zhipu"
	}
	return id
}

// ClearFlow empties the sample's traffic, as on a fresh install (the
// Routing page's empty state).
func (m *Mock) ClearFlow() {
	m.mu.Lock()
	m.st.ws.Flow = &Flow{Windows: map[string][]FlowEdge{}}
	m.mu.Unlock()
	m.notify(Change{Kind: "workspace"})
}

// stepFlow counts a request of path i in the sample's flow, as the
// gateway would.
func stepFlow(f *Flow, i int, now time.Time) {
	if f == nil {
		return
	}
	p := mockPaths[i]
	f.Now = now
	for w, edges := range f.Windows {
		found := false
		for j := range edges {
			e := &edges[j]
			if e.Session == p.session && e.Model == p.model && e.Provider == p.provider && e.Upstream == p.upstream && e.Refused == (p.refused != "") {
				e.Requests++
				e.InputTokens += p.tokens * 95 / 100
				e.OutputTokens += p.tokens * 5 / 100
				e.CostUSD += p.usd
				e.Last = now
				found = true
				break
			}
		}
		if !found {
			f.Windows[w] = append(edges, FlowEdge{Session: p.session, Model: p.model, Group: p.group, Tier: p.tier, Provider: p.provider,
				Upstream: p.upstream, AccountID: p.account, Account: p.label, Requests: 1, Last: now})
		}
	}
}
