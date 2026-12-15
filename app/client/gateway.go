package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"paddock/internal/netproxy"
)

// DefaultGateway is where the gateway listens.
const DefaultGateway = "http://127.0.0.1:3535"

// GatewayStatus mirrors GET /paddock/status (internal/gateway.Status).
type GatewayStatus struct {
	Providers []GatewayProvider       `json:"providers"`
	Groups    []Group                 `json:"groups"`
	Models    map[string]GatewayModel `json:"models,omitempty"`
	CostUSD   float64                 `json:"cost_usd"`
	CostCNY   float64                 `json:"cost_cny"`
	CNYPerUSD float64                 `json:"cny_per_usd"`
	Mask      *bool                   `json:"mask,omitempty"`
	Masking   *GatewayMasking         `json:"masking,omitempty"`
	Failover  string                  `json:"failover,omitempty"`
	OwnLogins []gwOwnLogin            `json:"own_logins,omitempty"`
	Direct    []DirectPick            `json:"direct,omitempty"`
}

// GatewayProvider is one provider of the gateway.
type GatewayProvider struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Strategy string `json:"strategy,omitempty"`
	Editable bool   `json:"editable,omitempty"`
	// Billing is the gateway's billing kind ("plan", "payg", "free",
	// "local"; "" from a gateway older than the field).
	Billing  string           `json:"billing_kind,omitempty"`
	Accounts []GatewayAccount `json:"accounts"`
}

// GatewayAccount is one account's state (pool.Snapshot inlined).
type GatewayAccount struct {
	Removable bool                     `json:"removable,omitempty"`
	Own       bool                     `json:"own,omitempty"`
	Key       string                   `json:"key,omitempty"`
	Machine   string                   `json:"machine,omitempty"`
	ID        string                   `json:"id"`
	Label     string                   `json:"label"`
	Plan      string                   `json:"plan,omitempty"`
	RestUntil time.Time                `json:"rest_until,omitzero"`
	RestWhy   string                   `json:"rest_why,omitempty"`
	Windows   map[string]GatewayWindow `json:"windows,omitempty"`
	Updated   time.Time                `json:"updated,omitzero"`
	Requests  int64                    `json:"requests"`
	TokensIn  int64                    `json:"tokens_in"`
	TokensOut int64                    `json:"tokens_out"`
	CostUSD   float64                  `json:"cost_usd,omitempty"`
	CostCNY   float64                  `json:"cost_cny,omitempty"`
	// Models is pool.ModelUsage by model: the cache's part of TokensIn.
	Models              map[string]GatewayModelUsage `json:"models,omitempty"`
	QuotaError          string                       `json:"quota_error,omitempty"`
	Caps                *GatewayCaps                 `json:"caps,omitempty"`
	Run                 *GatewayRun                  `json:"run,omitempty"`
	Sessions            []string                     `json:"sessions,omitempty"`
	Stale               bool                         `json:"stale,omitempty"`
	Credits             *Credits                     `json:"credits,omitempty"`
	CostTier            string                       `json:"cost_tier,omitempty"`
	TierLabel           string                       `json:"tier_label,omitempty"`
	TierReason          string                       `json:"tier_reason,omitempty"`
	LongWindowProtected bool                         `json:"long_window_protected,omitempty"`
	OffPeak             bool                         `json:"off_peak,omitempty"`
	IdleExpiring        bool                         `json:"idle_expiring,omitempty"`
	Paused              bool                         `json:"paused,omitempty"`
	PausedUntil         time.Time                    `json:"paused_until,omitzero"`
	Priority            string                       `json:"priority,omitempty"`
	Renews              string                       `json:"renews,omitempty"`
}

// GatewayModelUsage is pool.ModelUsage: one model's requests on an
// account; TokensIn counts every input token, CacheRead and CacheWrite the
// parts of it read from and written to the prompt cache.
type GatewayModelUsage struct {
	Requests   int64 `json:"requests"`
	TokensIn   int64 `json:"tokens_in"`
	TokensOut  int64 `json:"tokens_out"`
	CacheRead  int64 `json:"cache_read,omitempty"`
	CacheWrite int64 `json:"cache_write,omitempty"`
}

// GatewayRun is gateway.RunStatus: how a Claude account's latest run
// actually ran (interactive or -p), why, and a line for the page.
type GatewayRun struct {
	Mode      string `json:"mode"`
	Streaming bool   `json:"streaming,omitempty"`
	Why       string `json:"why,omitempty"`
	Version   string `json:"version,omitempty"`
	Note      string `json:"note,omitempty"`
}

// GatewayCaps is providers.Caps: what an account's plan offers beyond its
// models.
type GatewayCaps struct {
	Long        []string `json:"long,omitempty"`
	LongCredits []string `json:"long_credits,omitempty"`
	Fast        []string `json:"fast,omitempty"`
	FastNote    string   `json:"fast_note,omitempty"`
}

// gwSessionUsage is GET /paddock/usage/sessions (gateway.SessionUsage).
type gwSessionUsage struct {
	Session  string `json:"session"`
	Masked   int    `json:"masked,omitempty"`
	Accounts []struct {
		Provider     string  `json:"provider"`
		Label        string  `json:"label"`
		Requests     int     `json:"requests"`
		InputTokens  int64   `json:"input_tokens"`
		OutputTokens int64   `json:"output_tokens"`
		CostUSD      float64 `json:"cost_usd"`
		Windows      []struct {
			Name    string    `json:"name"`
			Kind    string    `json:"kind"`
			Used    float64   `json:"used_percent"`
			Share   float64   `json:"share_percent"`
			ResetAt time.Time `json:"reset_at"`
		} `json:"windows"`
	} `json:"accounts"`
}

// SessionUsage is what Paddock session id used of each pool account, nil
// from a gateway that does not say, and how many secrets masking kept
// from the vendors in its requests.
func (g *Gateway) SessionUsage(ctx context.Context, id string) ([]PoolUse, int) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(g.Base, "/")+"/paddock/usage/sessions?session="+url.QueryEscape(id), nil)
	if err != nil {
		return nil, 0
	}
	res, err := httpClient(g.HTTP).Do(req)
	if err != nil {
		return nil, 0
	}
	defer res.Body.Close()
	var l []gwSessionUsage
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&l) != nil {
		return nil, 0
	}
	masked := 0
	for _, s := range l {
		if s.Session == id {
			masked = s.Masked
		}
	}
	return poolUses(l, id), masked
}

func poolUses(l []gwSessionUsage, id string) []PoolUse {
	var out []PoolUse
	for _, s := range l {
		if s.Session != id {
			continue
		}
		for _, a := range s.Accounts {
			u := PoolUse{Account: a.Provider + " · " + a.Label, Requests: a.Requests, TokensIn: a.InputTokens, TokensOut: a.OutputTokens, CostUSD: a.CostUSD}
			for _, w := range a.Windows {
				kind := w.Kind
				if kind == "" {
					kind = w.Name
				}
				u.Windows = append(u.Windows, WindowShare{Kind: kind, Scope: windowScope(w.Name), Used: w.Used, Share: w.Share, ResetAt: w.ResetAt})
			}
			out = append(out, u)
		}
	}
	return out
}

// GatewayWindow is pool.Window.
type GatewayWindow struct {
	Kind        string    `json:"kind,omitempty"`
	UsedPercent float64   `json:"used_percent"`
	Minutes     int       `json:"window_minutes,omitempty"`
	ResetAt     time.Time `json:"reset_at,omitzero"`
	Used        float64   `json:"used,omitempty"`
	Limit       float64   `json:"limit,omitempty"`
	Balance     float64   `json:"balance,omitempty"`
	Currency    string    `json:"currency,omitempty"`
}

// GatewayModel is one upstream model's use.
type GatewayModel struct {
	Requests  int64   `json:"requests"`
	TokensIn  int64   `json:"tokens_in"`
	TokensOut int64   `json:"tokens_out"`
	CostUSD   float64 `json:"cost_usd,omitempty"`
	CostCNY   float64 `json:"cost_cny,omitempty"`
}

// GatewayMasking is what privacy masking did.
type GatewayMasking struct {
	Requests int64            `json:"requests"`
	Found    map[string]int64 `json:"found"`
	Restored int64            `json:"restored"`
}

// Gateway talks to the gateway's status API.
type Gateway struct {
	Base string
	HTTP *http.Client
}

// Status fetches the gateway's state.
func (g *Gateway) Status(ctx context.Context) (*GatewayStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(g.Base, "/")+"/paddock/status", nil)
	if err != nil {
		return nil, err
	}
	res, err := httpClient(g.HTTP).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gateway: %s", res.Status)
	}
	var s GatewayStatus
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&s); err != nil {
		return nil, fmt.Errorf("gateway: %w", err)
	}
	return &s, nil
}

// gwRoute is one entry of GET /paddock/routes (internal/gateway.RouteEntry).
type gwRoute struct {
	Time     time.Time `json:"time"`
	Model    string    `json:"model"`
	Group    string    `json:"group"`
	Provider string    `json:"provider"`
	Upstream string    `json:"upstream"`
	Account  string    `json:"account"`
	Reason   string    `json:"reason"`
	Status   int       `json:"status"`
	Latency  int       `json:"latency_ms"`
	Session  string    `json:"session"`
	// Own: the agent's own sign-in answered (passed through), not the pool.
	Own bool `json:"own"`
	// Tier is a difficulty-routed group's choice: light, standard, heavy.
	Tier       string `json:"tier"`
	TierReason string `json:"tier_reason"`
	// Why the session's request went to this account (sticky, order,
	// used_up, error); SwitchedFrom the session's account before, when
	// it changed. Notices are what the account did otherwise than asked.
	Why          string   `json:"why"`
	SwitchedFrom string   `json:"switched_from"`
	Notices      []string `json:"notices"`
	Decision     string   `json:"decision"`
	AccountID    string   `json:"account_id"`
	InputTokens  int64    `json:"input_tokens"`
	OutputTokens int64    `json:"output_tokens"`
	CacheRead    int64    `json:"cache_read_tokens"`
	CacheWrite   int64    `json:"cache_write_tokens"`
	CostUSD      float64  `json:"cost_usd"`
	// The reasons as codes (gateway reasons.go), when the gateway sends them.
	ReasonCodes  []ReasonCode  `json:"reason_codes"`
	TierCodes    []ReasonCode  `json:"tier_codes"`
	DecisionCode *DecisionCode `json:"decision_code"`
}

// Routes fetches the gateway's recent requests, newest first; nil from a
// gateway that does not keep them.
func (g *Gateway) Routes(ctx context.Context) []RouteEntry {
	return routeEntries(g.rawRoutes(ctx))
}

func (g *Gateway) rawRoutes(ctx context.Context) []gwRoute {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(g.Base, "/")+"/paddock/routes", nil)
	if err != nil {
		return nil
	}
	res, err := httpClient(g.HTTP).Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var l []gwRoute
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&l) != nil {
		return nil
	}
	return l
}

func routeEntries(l []gwRoute) []RouteEntry {
	if l == nil {
		return nil
	}
	out := make([]RouteEntry, 0, len(l))
	for _, r := range l {
		acct := r.Account
		if r.Own {
			acct = Zh(ownSignIn)
		} else if acct == "" {
			acct = r.Provider
		} else if r.Provider != "" {
			acct = r.Provider + " · " + acct
		}
		model := r.Model
		if r.Upstream != "" && r.Upstream != r.Model {
			model += " → " + r.Upstream
		}
		out = append(out, RouteEntry{Time: r.Time, Model: model, Group: r.Group, Account: acct, Icon: IconFor(r.Provider, r.Upstream),
			Reason: r.Reason, Status: r.Status, Latency: r.Latency, Tier: r.Tier, TierReason: r.TierReason,
			Decision: r.Decision, Session: r.Session, Provider: r.Provider, Upstream: r.Upstream, AccountID: r.AccountID,
			Tokens: r.InputTokens + r.OutputTokens, CostUSD: r.CostUSD,
			Split:       SplitTokens(r.InputTokens, r.CacheRead, r.CacheWrite, r.OutputTokens),
			ReasonCodes: r.ReasonCodes, TierCodes: r.TierCodes, DecisionCode: r.DecisionCode})
	}
	return out
}

func httpClient(c *http.Client) *http.Client {
	if c == nil {
		return netproxy.Local // the Hub's services: never through a proxy
	}
	return c
}

// providerIcons maps gateway provider kinds and preset ids to LobeHub
// icon keys (internal/providers/presets.go's Icon fields).
var providerIcons = map[string]string{
	"codex": "openai", "chatgpt": "openai", "openai": "openai", "gpt": "openai",
	"opus": "claude", "sonnet": "claude", "haiku": "claude",
	"copilot": "githubcopilot", "githubcopilot": "githubcopilot",
	"anthropic": "claude", "claude": "claude",
	"gemini": "gemini", "google": "gemini", "antigravity": "gemini",
	"xai": "xai", "grok": "xai", "mistral": "mistral",
	"zai": "zai", "glm": "zhipu", "zhipu": "zhipu", "bigmodel": "zhipu",
	"deepseek": "deepseek", "kimi": "kimi", "moonshot": "kimi",
	"minimax": "minimax", "hunyuan": "hunyuan", "tencent": "hunyuan",
	"bailian": "bailian", "dashscope": "bailian", "qwen": "bailian",
	"volcengine": "volcengine", "ark": "volcengine", "doubao": "volcengine",
	"qianfan": "baiducloud", "baidu": "baiducloud", "stepfun": "stepfun",
	"mimo": "xiaomimimo", "xiaomi": "xiaomimimo", "huawei": "huaweicloud",
	"longcat": "longcat", "openrouter": "openrouter", "siliconflow": "siliconcloud",
	"siliconcloud": "siliconcloud", "modelscope": "modelscope",
	"ollama": "ollama", "lmstudio": "lmstudio",
}

// IconFor guesses the icon key of a provider id or kind: the first known
// name it contains.
func IconFor(names ...string) string {
	for _, n := range names {
		n = strings.ToLower(n)
		if icon, ok := providerIcons[n]; ok {
			return icon
		}
	}
	for _, n := range names {
		n = strings.ToLower(n)
		for _, k := range iconKeys() {
			if strings.Contains(n, k) {
				return providerIcons[k]
			}
		}
	}
	return ""
}

// iconKeys are providerIcons' keys, longest first, so a search by
// substring is deterministic and prefers the most specific name.
var iconKeys = sync.OnceValue(func() []string {
	keys := make([]string, 0, len(providerIcons))
	for k := range providerIcons {
		if len(k) >= 3 {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	return keys
})

// categoryOf sorts a provider into the quota page's filters.
func categoryOf(id, kind string, a GatewayAccount) string {
	s := strings.ToLower(id + " " + kind + " " + a.Plan)
	switch {
	case strings.Contains(s, "ollama") || strings.Contains(s, "lmstudio") || strings.Contains(s, "local"):
		return "local"
	// The kinds that run on a person's sign-in are subscriptions, with or
	// without usage windows read yet (a Claude Team login has none at first).
	case kind == KindLAN: // another machine's pool: its subscriptions
		return "subscription"
	case strings.HasPrefix(kind, "home-"): // a program's own sign-in (providers.ProgramHomes)
		return "subscription"
	case kind == "codex" || kind == "copilot" || kind == "claude" || kind == "antigravity" ||
		kind == "gemini-cli" || kind == "grok" || strings.Contains(s, "claude-sub") || strings.Contains(s, "subscription"):
		return "subscription"
	case strings.Contains(s, "coding") || strings.Contains(s, "token-plan") || strings.Contains(s, "token_plan") || strings.Contains(s, "plan"):
		return "coding-plan"
	}
	for _, w := range a.Windows {
		if w.Kind != "" && w.Kind != "balance" {
			return "coding-plan"
		}
	}
	return "payg"
}

// Accounts turns the gateway's providers into pool accounts.
func (s *GatewayStatus) Accounts() []Account {
	now := time.Now()
	var out []Account
	for _, p := range s.Providers {
		for _, a := range p.Accounts {
			acc := Account{
				ID: p.ID + "/" + a.ID, Provider: p.ID, Kind: p.Kind, Strategy: p.Strategy, Editable: p.Editable, Removable: a.Removable, Own: a.Own, Key: a.Key, Machine: a.Machine, Label: a.Label, Plan: a.Plan,
				Icon: IconFor(p.ID, p.Kind), Category: categoryOf(p.ID, p.Kind, a), Billing: p.Billing,
				RestUntil: a.RestUntil, RestWhy: a.RestWhy, Requests: a.Requests,
				TokensIn: a.TokensIn, TokensOut: a.TokensOut, CostUSD: a.CostUSD, CostCNY: a.CostCNY,
				Error: a.QuotaError, Sessions: a.Sessions, Read: a.Updated, Stale: a.Stale, Credits: a.Credits,
				CostTier: a.CostTier, TierLabel: a.TierLabel, TierReason: a.TierReason,
				LongWindowProtected: a.LongWindowProtected, OffPeak: a.OffPeak, IdleExpiring: a.IdleExpiring,
				Paused: a.Paused, PausedUntil: a.PausedUntil, Priority: a.Priority, Renews: a.Renews,
			}
			for _, m := range a.Models {
				acc.CacheRead += m.CacheRead
				acc.CacheWrite += m.CacheWrite
			}
			if c := a.Caps; c != nil {
				acc.Long, acc.LongCredits, acc.Fast, acc.FastNote = c.Long, c.LongCredits, c.Fast, c.FastNote
			}
			if r := a.Run; r != nil {
				acc.RunMode, acc.RunWhy, acc.RunVersion, acc.RunNote = r.Mode, r.Why, r.Version, r.Note
			}
			if acc.Label == "" {
				acc.Label = a.ID
			}
			// By kind, and within one (Claude's week for all models, then
			// its weeks for one model) the general one first, in a set order.
			names := slices.Sorted(maps.Keys(a.Windows))
			slices.SortStableFunc(names, func(x, y string) int { return len(x) - len(y) })
			for _, k := range []string{"5h", "day", "week", "month", "balance"} {
				for _, name := range names {
					w := a.Windows[name]
					kind := w.Kind
					if kind == "" {
						kind = name
					}
					if kind != k {
						continue
					}
					q := QuotaWindow{Kind: kind, Scope: windowScope(name), UsedPercent: w.UsedPercent, ResetAt: w.ResetAt,
						Used: w.Used, Limit: w.Limit, Balance: w.Balance, Currency: w.Currency}
					acc.Windows = append(acc.Windows, q.Current(now))
				}
			}
			out = append(out, acc)
		}
	}
	return out
}

// windowScope is what a window limits when it is not the whole plan: one
// model family (Claude's seven_day_opus; Antigravity's "Gemini 5h" and
// "Claude & GPT week"; a model's own quota), or the use beyond the plan.
// A window named for its length alone has none.
func windowScope(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	switch n {
	case "", "primary", "secondary", "5h", "five_hour", "day", "daily", "week", "weekly", "seven_day",
		"month", "monthly", "balance", "tokens", "requests":
		return ""
	}
	for _, m := range [][2]string{{"opus", "Opus"}, {"sonnet", "Sonnet"}, {"haiku", "Haiku"}, {"overage", "Extra usage"}, {"oauth_apps", "Apps"}} {
		if strings.HasPrefix(n, "seven_day_") && strings.Contains(n, m[0]) {
			return m[1]
		}
	}
	// "<family> <kind>", as Antigravity's groups.
	for _, k := range []string{" 5h", " day", " week", " month"} {
		if strings.HasSuffix(n, k) {
			return strings.TrimSpace(name[:len(name)-len(k)])
		}
	}
	// A model's own quota keeps its id; a feature's (snake_case) reads.
	if !strings.Contains(name, "_") {
		return name
	}
	out := strings.ReplaceAll(name, "_", " ")
	return strings.ToUpper(out[:1]) + out[1:]
}
