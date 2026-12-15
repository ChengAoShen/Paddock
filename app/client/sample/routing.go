package sample

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"paddock/app/client"
)

// mockModelIDs are the models the sample's gateway lists.
var mockModelIDs = []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "gpt-6.2-sol", "gpt-6-luna",
	"gemini-3.1-pro", "glm-5.3", "kimi-k3", "MiniMax-M3", "deepseek-v4-pro", "qwen3-coder:30b", "hunyuan-t1"}

func mockGroups() []client.Group {
	return []client.Group{
		{ID: "auto", Models: []string{}, Automatic: true, Tiers: &client.Tiers{Light: "group/fast", Standard: "group/balanced", Heavy: "group/best"},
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
		{ID: "review", Models: []string{}, Tiers: &client.Tiers{Light: "claude/claude-haiku-5-5", Heavy: "claude/claude-opus-5-5"},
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
	sig []client.ReasonCode
	dec client.ReasonCode
}

var mockPaths = []mockPath{
	{session: "a-lead", model: "claude-opus-5-5", provider: "claude", upstream: "claude-opus-5-5", account: "max", label: "Claude Max", icon: "claude", perHour: 46, tokens: 42_000, usd: 0.21, why: "session sticky (prompt cache)"},
	{session: "a-tests", model: "group/auto", group: "auto", tier: "light", provider: "claude", upstream: "claude-haiku-5-5", account: "max", label: "Claude Max", icon: "claude", perHour: 30, tokens: 9_000, usd: 0.01,
		why: `light: short prompt, "rename" → claude-haiku-5-5 on Claude Max, its quota renews soonest`,
		sig: []client.ReasonCode{{Code: "short_prompt"}, {Code: "light_word", Args: []string{"rename"}}}, dec: client.ReasonCode{Code: "strategy", Args: []string{"smart"}}},
	{session: "a-tests", model: "group/auto", group: "auto", tier: "heavy", provider: "claude", upstream: "claude-opus-5-5", account: "max", label: "Claude Max", icon: "claude", perHour: 14, tokens: 61_000, usd: 0.38,
		why: `heavy: effort high, 64k-token context, "refactor" → claude-opus-5-5 on Claude Max, its quota renews soonest`,
		sig: []client.ReasonCode{{Code: "effort", Args: []string{"high"}}, {Code: "context", Args: []string{"64"}}, {Code: "heavy_words", Args: []string{"refactor"}}},
		dec: client.ReasonCode{Code: "strategy", Args: []string{"smart"}}},
	{session: "a-docs", model: "group/auto", group: "auto", tier: "standard", provider: "codex", upstream: "gpt-6.2-sol", account: "pro", label: "ChatGPT Pro", icon: "openai", perHour: 22, tokens: 24_000, usd: 0.09,
		why: "standard: long prompt → gpt-6.2-sol on ChatGPT Pro, its quota renews soonest",
		sig: []client.ReasonCode{{Code: "long_prompt"}}, dec: client.ReasonCode{Code: "strategy", Args: []string{"smart"}}},
	{session: "a-ci", model: "group/auto", group: "auto", tier: "light", provider: "deepseek", upstream: "deepseek-v4-pro", account: "api", label: "DeepSeek API", icon: "deepseek", perHour: 18, tokens: 7_000, usd: 0.004,
		why: "light: background request (generate a concise) → deepseek-v4-pro on DeepSeek API, claude-haiku-5-5 was used up or failing",
		sig: []client.ReasonCode{{Code: "background", Args: []string{"generate a concise"}}}, dec: client.ReasonCode{Code: "passed", Args: []string{"claude-haiku-5-5"}}},
	{session: "a-backend", model: "group/coding", group: "coding", provider: "codex", upstream: "gpt-6.2-sol", account: "pro", label: "ChatGPT Pro", icon: "openai", perHour: 40, tokens: 31_000, usd: 0.12, why: "first by smart"},
	{session: "a-backend", model: "group/coding", group: "coding", provider: "codex", upstream: "gpt-6.2-sol", account: "pro", label: "ChatGPT Pro", icon: "openai", refused: "rate limited", perHour: 3},
	{session: "a-backend", model: "group/coding", group: "coding", provider: "zhipu-coding", upstream: "glm-5.3", account: "coding", label: "GLM Coding Plan", icon: "zhipu", perHour: 12, tokens: 28_000, usd: 0.02, why: "failover: 1 earlier tries failed"},
	{session: "a-flaky", model: "gpt-6.2-sol", provider: "codex", upstream: "gpt-6.2-sol", account: "pro", label: "ChatGPT Pro", icon: "openai", perHour: 15, tokens: 19_000, usd: 0.07, why: "first by smart"},
	{session: "a-review", model: "group/cheap", group: "cheap", provider: "deepseek", upstream: "deepseek-v4-pro", account: "api", label: "DeepSeek API", icon: "deepseek", perHour: 20, tokens: 16_000, usd: 0.008, why: "first by pace"},
	{session: "a-review", model: "group/cheap", group: "cheap", provider: "minimax", upstream: "MiniMax-M3", account: "token-plan", label: "MiniMax Token Plan", icon: "minimax", perHour: 8, tokens: 14_000, usd: 0.006, why: "first by pace"},
	{session: "a-pv-claude", model: "group/best", group: "best", provider: "claude", upstream: "claude-opus-5-5", account: "max", label: "Claude Max", icon: "claude", perHour: 10, tokens: 38_000, usd: 0.19,
		why: "strongest available → claude-opus-5-5 on Claude Max, same account as last time, its prompt cache is there",
		dec: client.ReasonCode{Code: "sticky"}},
	{session: "a-pv-kimi", model: "group/long-context", group: "long-context", provider: "kimi-code", upstream: "kimi-k3", account: "code", label: "Kimi Code", icon: "kimi", refused: "used up", perHour: 6},
	{session: "a-pv-kimi", model: "group/long-context", group: "long-context", provider: "claude", upstream: "claude-sonnet-5-5", account: "max", label: "Claude Max", icon: "claude", perHour: 6, tokens: 88_000, usd: 0.27, why: "failover: 1 earlier tries failed"},
}

// mockFlow is the sample's traffic counted as the gateway counts it.
func mockFlow(now time.Time) *client.Flow {
	f := &client.Flow{Now: now, Windows: map[string][]client.FlowEdge{}}
	for _, win := range []struct {
		name  string
		scale float64
	}{{"5m", 1.0 / 12}, {"1h", 1}, {"today", 7.5}} {
		var edges []client.FlowEdge
		for i, p := range mockPaths {
			n := int(float64(p.perHour)*win.scale + 0.5)
			if win.name == "5m" && n == 0 && i%3 == 0 {
				n = 1
			}
			if n == 0 {
				continue
			}
			e := client.FlowEdge{Session: p.session, Model: p.model, Group: p.group, Tier: p.tier, Provider: p.provider, Upstream: p.upstream,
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
func mockRouteLog(now time.Time) []client.RouteEntry {
	var out []client.RouteEntry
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
			e := client.RouteEntry{Time: at.UTC().Truncate(time.Second), Model: model, Group: p.group, Account: mockProviderName(p.provider) + " · " + p.label, Icon: p.icon,
				Reason: p.why, Status: 200, Latency: 700 + (i*370+round*130)%2600, Tier: p.tier, Session: p.session, Provider: p.provider,
				Upstream: p.upstream, AccountID: p.account, Tokens: p.tokens, CostUSD: p.usd}
			e.ReasonCodes = mockReasonCodes(p.why)
			if len(p.why) > 0 && (p.group == "auto" || p.group == "best") {
				e.Decision, e.Reason = p.why, "first by smart"
				e.ReasonCodes = []client.ReasonCode{{Code: "first_by", Args: []string{"smart"}}}
				dg := p.group
				if p.tier != "" {
					e.TierReason, _, _ = strings.Cut(strings.TrimPrefix(p.why, p.tier+": "), " → ")
					e.TierCodes = p.sig
					dg = map[string]string{"light": "fast", "standard": "balanced", "heavy": "best"}[p.tier]
				}
				e.DecisionCode = &client.DecisionCode{Group: dg, Model: p.upstream, Account: p.label, Why: p.dec}
			}
			out = append(out, e)
			at = at.Add(-time.Duration(5+i%4*6) * time.Second)
		}
	}
	return out
}

// mockReasonCodes are the codes the gateway sends beside a reason of
// its own.
func mockReasonCodes(why string) []client.ReasonCode {
	if by, ok := strings.CutPrefix(why, "first by "); ok {
		return []client.ReasonCode{{Code: "first_by", Args: []string{by}}}
	}
	switch why {
	case "session sticky (prompt cache)":
		return []client.ReasonCode{{Code: "sticky"}}
	case "failover: 1 earlier tries failed":
		return []client.ReasonCode{{Code: "failover", Args: []string{"1"}}}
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
	m.st.ws.Flow = &client.Flow{Windows: map[string][]client.FlowEdge{}}
	m.mu.Unlock()
	m.notify(client.Change{Kind: "workspace"})
}

// stepFlow counts a request of path i in the sample's flow, as the
// gateway would.
func stepFlow(f *client.Flow, i int, now time.Time) {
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
			f.Windows[w] = append(edges, client.FlowEdge{Session: p.session, Model: p.model, Group: p.group, Tier: p.tier, Provider: p.provider,
				Upstream: p.upstream, AccountID: p.account, Account: p.label, Requests: 1, Last: now})
		}
	}
}

// groupUsers is where a group is named among groups.
func groupUsers(gs []client.Group, id string) []string {
	ref := "group/" + id
	var out []string
	for _, g := range gs {
		if g.ID == id {
			continue
		}
		uses := slices.Contains(g.Models, ref) || g.Fallback == ref
		if t := g.Tiers; t != nil && (t.Light == ref || t.Standard == ref || t.Heavy == ref) {
			uses = true
		}
		if uses {
			out = append(out, "group/"+g.ID)
		}
	}
	return out
}

// mockAutomatic is the sample's automatic groups, as the gateway computes them.
func mockAutomatic(id string) (client.Group, bool) {
	for _, g := range mockGroups() {
		if g.ID == id && g.Automatic {
			return g, true
		}
	}
	return client.Group{}, false
}

func (m *Mock) PutGroup(ctx context.Context, g client.Group, create bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	defer m.notify(client.Change{Kind: "workspace"})
	gs := m.st.ws.Groups
	i := slices.IndexFunc(gs, func(x client.Group) bool { return x.ID == g.ID })
	if create && (i >= 0 || client.IsAutomaticGroup("group/"+g.ID)) {
		return &gwError{g.ID + " is taken"}
	}
	if len(g.Models) == 0 && g.Tiers == nil {
		return &gwError{"a group needs at least one model"}
	}
	if i >= 0 && gs[i].Automatic {
		cur := gs[i]
		cur.Customised = true
		if g.Tiers != nil {
			t := *g.Tiers
			cur.Tiers = &t
			for _, tier := range []string{"light", "standard", "heavy"} {
				if r := t.Ref(tier); r != "" && !strings.HasPrefix(r, "group/") {
					cur.Picks[tier] = r
				}
			}
		}
		if g.Auto && len(g.Models) > 0 {
			cur.Models = append(slices.Clone(g.Models), slices.DeleteFunc(slices.Clone(cur.Models), func(r string) bool { return slices.Contains(g.Models, r) })...)
			cur.Picks = map[string]string{"": g.Models[0]}
		}
		gs[i] = cur
		return nil
	}
	if i >= 0 {
		gs[i] = g
	} else {
		m.st.ws.Groups = append(gs, g)
	}
	m.st.ws.Models = client.ModelList(mockModelIDs, m.st.ws.Groups)
	return nil
}

func (m *Mock) DeleteGroup(ctx context.Context, id string, force bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	gs := m.st.ws.Groups
	i := slices.IndexFunc(gs, func(x client.Group) bool { return x.ID == id })
	if i < 0 {
		return &gwError{"no group " + id}
	}
	if gs[i].Automatic {
		if a, ok := mockAutomatic(id); ok {
			gs[i] = a
		}
	} else {
		if used := groupUsers(gs, id); len(used) > 0 && !force {
			return &client.InUse{UsedBy: used}
		}
		m.st.ws.Groups = slices.Delete(gs, i, i+1)
		m.st.ws.Models = client.ModelList(mockModelIDs, m.st.ws.Groups)
	}
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

// SetTiers in the sample: the group's tiers, made when missing.
func (m *Mock) SetTiers(ctx context.Context, group string, tiers *client.Tiers) error {
	if tiers == nil {
		return m.DeleteGroup(ctx, group, true)
	}
	m.mu.Lock()
	i := slices.IndexFunc(m.st.ws.Groups, func(x client.Group) bool { return x.ID == group })
	m.mu.Unlock()
	return m.PutGroup(ctx, client.Group{ID: group, Models: []string{}, Tiers: tiers}, i < 0)
}

// TryRoute in the sample: the tier a shape scores, and the group's first models.
func (m *Mock) TryRoute(ctx context.Context, model, shape string) (*client.TryResult, error) {
	return m.TryRouteForHarness(ctx, model, "", shape)
}

func (m *Mock) TryRouteForHarness(ctx context.Context, model, harness, shape string) (*client.TryResult, error) {
	return m.TryRouteAs(ctx, model, harness, "", shape)
}

// TryRouteAs in the sample: the gateway's group rules, roughly: the
// default for role, the listed accounts, the switch threshold.
func (m *Mock) TryRouteAs(ctx context.Context, model, harness, role, shape string) (*client.TryResult, error) {
	m.mu.Lock()
	gs := slices.Clone(m.st.ws.Groups)
	accts := slices.Clone(m.st.ws.Accounts)
	m.mu.Unlock()
	res := &client.TryResult{Model: model, RoutedAs: model, Strategy: "smart", Role: role}
	find := func(ref string) (client.Group, bool) {
		i := slices.IndexFunc(gs, func(g client.Group) bool { return "group/"+g.ID == ref })
		if i < 0 {
			return client.Group{}, false
		}
		return gs[i], true
	}
	if model == "group/auto" && role != "" {
		for _, g := range gs {
			if slices.Contains(g.DefaultFor, role) {
				res.Defaulted, res.DefaultGroup, res.RoutedAs = role, g.ID, "group/"+g.ID
				model = res.RoutedAs
				break
			}
		}
	}
	g, ok := find(model)
	if ok && g.Tiers != nil {
		tier := map[string][2]string{
			"short": {"light", `short prompt, "rename"`},
			"heavy": {"heavy", `effort high, long prompt, "refactor"`},
			"tools": {"standard", "no strong signal"},
		}[shape]
		res.Tier, res.TierReason = tier[0], tier[1]
		res.RoutedAs = g.Tiers.Ref(res.Tier)
		g, ok = find(res.RoutedAs)
	}
	refs := []string{res.RoutedAs}
	var moved []client.TrySlot
	if ok {
		refs = g.Models
		if g.Strategy != "" {
			res.Strategy = g.Strategy
		}
		if len(g.Slots) > 0 || g.SwitchBelow > 0 || g.SwitchAfter > 0 {
			res.Rules = &client.TryRules{Group: g.ID, SwitchBelow: g.SwitchBelow, SwitchAfter: g.SwitchAfter, Listed: len(g.Slots) > 0}
		}
	}
	listed := func(ref, acct string) bool {
		if !ok || len(g.Slots) == 0 {
			return true
		}
		named := false
		for _, s := range g.Slots {
			if s.Ref == ref {
				named = true
				if s.Account == "" || s.Account == acct {
					return true
				}
			}
		}
		return !named
	}
	allPaused := true
	for _, r := range refs {
		pid, model, _ := strings.Cut(r, "/")
		for _, a := range accts {
			if a.Provider != pid {
				continue
			}
			used := -1.0
			for _, w := range a.Windows {
				used = max(used, w.UsedPercent)
			}
			s := client.TrySlot{
				Provider:            pid,
				Model:               model,
				AccountID:           strings.TrimPrefix(a.ID, pid+"/"),
				Account:             a.Label,
				Used:                used,
				CostTier:            a.CostTier,
				TierReason:          a.TierReason,
				LongWindowProtected: a.LongWindowProtected,
				NativeHarness:       harness != "" && strings.EqualFold(pid, harness),
			}
			switch {
			case !listed(r, s.AccountID):
				s.Skip = "not_listed"
				res.Skipped = append(res.Skipped, s)
				continue
			case a.Paused:
				s.Skip = "paused"
				res.Skipped = append(res.Skipped, s)
				res.Paused = append(res.Paused, pid+"/"+s.AccountID)
				continue
			}
			allPaused = false
			switch {
			case used >= 100:
				s.Skip = "spent"
				res.Skipped = append(res.Skipped, s)
			case a.RestUntil.After(time.Now()):
				s.Skip = "resting"
				res.Skipped = append(res.Skipped, s)
			case ok && g.SwitchBelow > 0 && used >= 0 && 100-used < float64(g.SwitchBelow):
				s.Moved = "low"
				moved = append(moved, s)
			default:
				res.Slots = append(res.Slots, s)
			}
		}
	}
	res.Slots = append(res.Slots, moved...)
	if len(res.Slots) == 0 {
		if allPaused && len(res.Paused) > 0 {
			res.Nothing = "every account for it is paused"
			return res, nil
		}
		res.Paused = nil
		res.Nothing = "every account for it is resting or used up"
		return res, nil
	}
	res.Paused = nil
	res.NoSticky = true
	s := res.Slots[0]
	head := res.Tier
	if head != "" {
		head += ": " + res.TierReason
	} else {
		head = map[string]string{"group/best": "strongest available", "group/fast": "fastest available", "group/balanced": "mid-strength"}[model]
		if head == "" {
			head = model
		}
	}
	res.Decision = fmt.Sprintf("%s → %s on %s, its quota renews soonest", head, s.Model, s.Account)
	return res, nil
}

// mockExport is the sample's routing setup, as the gateway exports it.
func (m *Mock) mockExport() map[string]any {
	var gs []map[string]any
	for _, g := range m.st.ws.Groups {
		if g.Automatic && !g.Customised {
			continue
		}
		b := client.GroupBody(g)
		b["id"] = g.ID
		gs = append(gs, b)
	}
	return map[string]any{"paddock_routing": 1, "groups": gs, "failover": m.st.ws.Failover}
}

func (m *Mock) ExportRouting(ctx context.Context) ([]byte, error) {
	m.mu.Lock()
	f := m.mockExport()
	m.mu.Unlock()
	return json.MarshalIndent(f, "", "  ")
}

func (m *Mock) ImportRouting(ctx context.Context, file []byte, mapping map[string]string, apply bool) (*client.ImportPreview, error) {
	if err := client.CheckRoutingFile(file); err != nil {
		return nil, err
	}
	var f struct {
		Groups   []client.Group `json:"groups"`
		Failover string         `json:"failover"`
	}
	if err := json.Unmarshal(file, &f); err != nil {
		return nil, client.ErrNotRouting
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	providers := map[string]bool{}
	for _, a := range m.st.ws.Accounts {
		providers[a.Provider] = true
	}
	has := func(ref string) bool {
		if id, ok := strings.CutPrefix(ref, "group/"); ok {
			return slices.ContainsFunc(m.st.ws.Groups, func(g client.Group) bool { return g.ID == id }) ||
				slices.ContainsFunc(f.Groups, func(g client.Group) bool { return g.ID == id })
		}
		pid, _, _ := strings.Cut(ref, "/")
		return providers[pid]
	}
	pv := &client.ImportPreview{}
	missing := map[string][]string{}
	var out []client.Group
	for _, g := range f.Groups {
		var models []string
		for _, r := range g.Models {
			if has(r) {
				models = append(models, r)
				continue
			}
			missing[r] = append(missing[r], g.ID)
			if to := mapping[r]; to != "" && has(to) {
				models = append(models, to)
			}
		}
		g.Models = models
		if len(models) == 0 && g.Tiers == nil {
			pv.Dropped = append(pv.Dropped, g.ID)
			continue
		}
		if slices.ContainsFunc(m.st.ws.Groups, func(x client.Group) bool { return x.ID == g.ID }) {
			pv.Replaced = append(pv.Replaced, g.ID)
		} else {
			pv.Added = append(pv.Added, g.ID)
		}
		out = append(out, g)
	}
	for r, gs := range missing {
		pv.Missing = append(pv.Missing, client.MissingRef{Ref: r, Groups: gs})
	}
	slices.SortFunc(pv.Missing, func(a, b client.MissingRef) int { return strings.Compare(a.Ref, b.Ref) })
	if f.Failover != "" && f.Failover != m.st.ws.Failover {
		pv.Failover = f.Failover
	}
	if !apply {
		return pv, nil
	}
	was := slices.Clone(m.st.ws.Groups)
	m.undo = &mockUndo{groups: was, failover: m.st.ws.Failover}
	for _, g := range out {
		if i := slices.IndexFunc(m.st.ws.Groups, func(x client.Group) bool { return x.ID == g.ID }); i >= 0 {
			auto := m.st.ws.Groups[i].Automatic
			g.Automatic, g.Customised = auto, auto
			m.st.ws.Groups[i] = g
		} else {
			m.st.ws.Groups = append(m.st.ws.Groups, g)
		}
	}
	if f.Failover != "" {
		m.st.ws.Failover = f.Failover
	}
	m.st.ws.Models = client.ModelList(mockModelIDs, m.st.ws.Groups)
	pv.Applied = true
	m.notify(client.Change{Kind: "workspace"})
	return pv, nil
}

// mockUndo is the sample's setup before its last import.
type mockUndo struct {
	groups   []client.Group
	failover string
}

func (m *Mock) UndoImport(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.undo == nil {
		return &gwError{"no import to undo"}
	}
	m.st.ws.Groups, m.st.ws.Failover = m.undo.groups, m.undo.failover
	m.st.ws.Models = client.ModelList(mockModelIDs, m.st.ws.Groups)
	m.undo = nil
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func (m *Mock) PoolSummary(ctx context.Context) (*client.PoolSummary, error) {
	m.mu.Lock()
	accts := slices.Clone(m.st.ws.Accounts)
	m.mu.Unlock()
	now := time.Now().UTC()
	out := &client.PoolSummary{At: now, Harnesses: map[string]client.HarnessRecommendation{}}
	byProv := map[string]*client.ProviderSummary{}
	for _, a := range accts {
		ps := byProv[a.Provider]
		if ps == nil {
			ps = &client.ProviderSummary{ID: a.Provider, Kind: a.Kind, BillingKind: a.Category, BestRemainingPct: -1, CostTier: a.CostTier}
			byProv[a.Provider] = ps
		}
		if a.RestUntil.After(now) {
			ps.RestingAccounts++
			continue
		}
		ps.HealthyAccounts++
		if a.LongWindowProtected {
			ps.ProtectedAccounts++
		}
		if a.OffPeak {
			ps.OffPeak = true
		}
		for _, w := range a.Windows {
			rem := max(100-w.UsedPercent, 0)
			if ps.BestRemainingPct < 0 || rem > ps.BestRemainingPct {
				ps.BestRemainingPct = rem
			}
			if !w.ResetAt.IsZero() && (ps.SoonestResetAt.IsZero() || w.ResetAt.Before(ps.SoonestResetAt)) {
				ps.SoonestResetAt = w.ResetAt
			}
		}
	}
	for _, ps := range byProv {
		out.Providers = append(out.Providers, *ps)
	}
	slices.SortFunc(out.Providers, func(a, b client.ProviderSummary) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}
