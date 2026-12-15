package client

import (
	"time"
)

// Account is one subscription or key in the pool.
type Account struct {
	ID string `json:"id"`
	// Mask is an API-key account's masked key ("sk-…1234"), which its
	// Label no longer is: the name is the provider's (NameAccounts).
	Mask      string `json:"mask,omitempty"`
	Provider  string `json:"provider"`
	Kind      string `json:"kind,omitempty"`      // the provider's kind (claude, codex…)
	Strategy  string `json:"strategy,omitempty"`  // how its provider's accounts take turns
	Editable  bool   `json:"editable,omitempty"`  // an API key Paddock added: its key changes, it can go
	Removable bool   `json:"removable,omitempty"` // signed in through Paddock: signing out removes it
	// Own: the agent's own default sign-in (Claude Code's, Codex's), the
	// one your own agents and Paddock's direct sessions use too.
	Own bool `json:"own,omitempty"`
	// Key is who a signed-in account is, hashed (MachineSignIn.Key);
	// Machine is the machine its sign-in was copied from ("" for one
	// signed in on the Hub).
	Key      string `json:"key,omitempty"`
	Machine  string `json:"machine,omitempty"`
	Label    string `json:"label"`
	Plan     string `json:"plan,omitempty"`
	Icon     string `json:"icon"`
	Category string `json:"category"` // subscription | coding-plan | payg | local
	// Billing is the gateway's billing kind (GatewayProvider.Billing).
	Billing   string        `json:"billing,omitempty"`
	Windows   []QuotaWindow `json:"windows"`
	RestUntil time.Time     `json:"rest_until,omitzero"`
	RestWhy   string        `json:"rest_why,omitempty"`
	Requests  int64         `json:"requests"`
	TokensIn  int64         `json:"tokens_in"`
	TokensOut int64         `json:"tokens_out"`
	// CacheRead and CacheWrite are the parts of TokensIn read from and
	// written to the prompt cache.
	CacheRead  int64   `json:"cache_read,omitempty"`
	CacheWrite int64   `json:"cache_write,omitempty"`
	CostUSD    float64 `json:"cost_usd"`
	CostCNY    float64 `json:"cost_cny"`
	Error      string  `json:"error,omitempty"`
	// What the plan offers beyond its models: the models whose 1M context
	// it includes (Long) or has on usage credits (LongCredits), and those
	// with fast mode, which FastNote qualifies (on usage credits).
	Long        []string `json:"long,omitempty"`
	LongCredits []string `json:"long_credits,omitempty"`
	Fast        []string `json:"fast,omitempty"`
	FastNote    string   `json:"fast_note,omitempty"`
	// How a Claude account's latest run actually ran: RunMode is
	// "interactive" or "print" (claude -p, which uses more of the plan),
	// RunWhy why, RunVersion the Claude Code that ran, and RunNote a line
	// to show when it fell back to -p ("" for none).
	RunMode    string `json:"run_mode,omitempty"`
	RunWhy     string `json:"run_why,omitempty"`
	RunVersion string `json:"run_version,omitempty"`
	RunNote    string `json:"run_note,omitempty"`
	// Sessions are the Paddock sessions on this account now (their last
	// request was answered by it, lately).
	Sessions []string `json:"sessions,omitempty"`
	// Read is when the Hub last read the windows; Stale: they were read
	// before the Hub last started, or long ago (shown with their age).
	Read  time.Time `json:"read,omitzero"`
	Stale bool      `json:"stale,omitempty"`
	// Credits is what the account holds besides its windows (a ChatGPT
	// account's credits), nil when its vendor tells none.
	Credits *Credits `json:"credits,omitempty"`
	// Cost tier and protection metadata computed by the gateway's quota brain.
	CostTier            string `json:"cost_tier,omitempty"`
	TierLabel           string `json:"tier_label,omitempty"`
	TierReason          string `json:"tier_reason,omitempty"`
	LongWindowProtected bool   `json:"long_window_protected,omitempty"`
	OffPeak             bool   `json:"off_peak,omitempty"`
	IdleExpiring        bool   `json:"idle_expiring,omitempty"`
	// The person's settings for the account (gateway.json "accounts"):
	// Paused keeps routing off it; Priority is "first", "last" or ""
	// (normal), among its provider's accounts; Renews is the day its plan
	// renews, YYYY-MM-DD, as entered ("" unknown).
	// PausedUntil is when a paused account is used again by itself (zero:
	// until resumed).
	Paused      bool      `json:"paused,omitempty"`
	PausedUntil time.Time `json:"paused_until,omitzero"`
	Priority    string    `json:"priority,omitempty"`
	Renews      string    `json:"renews,omitempty"`
}

// AccountPrefs are an account's settings as the Hub keeps them.
type AccountPrefs struct {
	Paused      bool      `json:"paused,omitempty"`
	PausedUntil time.Time `json:"paused_until,omitzero"`
	Priority    string    `json:"priority,omitempty"`
	Renews      string    `json:"renews,omitempty"`
}

// Prefs are a's settings.
func (a Account) Prefs() AccountPrefs {
	return AccountPrefs{Paused: a.Paused, PausedUntil: a.PausedUntil, Priority: a.Priority, Renews: a.Renews}
}

// PoolSummary mirrors GET /paddock/pool/summary: real-time pool headroom,
// per-harness native recommendations, and idle expiring quota signals.
type PoolSummary struct {
	At           time.Time                        `json:"at"`
	Providers    []ProviderSummary                `json:"providers"`
	Harnesses    map[string]HarnessRecommendation `json:"harnesses,omitempty"`
	IdleExpiring []ExpiringQuota                  `json:"idle_expiring,omitempty"`
}

// ProviderSummary is one provider's live headroom in PoolSummary.
type ProviderSummary struct {
	ID                string    `json:"id"`
	Kind              string    `json:"kind"`
	BillingKind       string    `json:"billing_kind"`
	HealthyAccounts   int       `json:"healthy_accounts"`
	ProtectedAccounts int       `json:"protected_accounts,omitempty"`
	RestingAccounts   int       `json:"resting_accounts,omitempty"`
	BestRemainingPct  float64   `json:"best_remaining_percent"`
	SoonestResetAt    time.Time `json:"soonest_reset_at,omitzero"`
	CostTier          string    `json:"cost_tier,omitempty"`
	OffPeak           bool      `json:"off_peak,omitempty"`
	RecommendedModel  string    `json:"recommended_model,omitempty"`
	Models            []string  `json:"models,omitempty"`
}

// HarnessRecommendation names the best healthy native (provider, model,
// account) for one agent harness right now.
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

// ExpiringQuota is a periodic subscription account with verified expiring
// quota suitable for opportunistic work.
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

// Credits is pool.Credits: with On, the account goes on past a used-up
// window on them (the vendor spends them), Balance left when Told.
type Credits struct {
	On        bool    `json:"on"`
	Unlimited bool    `json:"unlimited,omitempty"`
	Balance   float64 `json:"balance,omitempty"`
	Told      bool    `json:"told,omitempty"`
}

// OnCredits reports whether the account goes on past a used-up window
// on its credits.
func (a *Account) OnCredits() bool { return a != nil && a.Credits != nil && a.Credits.On }

// PoolUse is what a session used of one pool account (the gateway's
// estimate: its requests' part of what the account served in each window).
type PoolUse struct {
	Account   string        `json:"account"` // provider · label
	Requests  int           `json:"requests"`
	TokensIn  int64         `json:"tokens_in"`
	TokensOut int64         `json:"tokens_out"`
	CostUSD   float64       `json:"cost_usd,omitempty"`
	Windows   []WindowShare `json:"windows,omitempty"`
}

// WindowShare is a session's share of one window of an account: Share
// percent of the whole window, which is Used percent full.
type WindowShare struct {
	Kind    string    `json:"kind"`            // 5h | day | week | month
	Scope   string    `json:"scope,omitempty"` // Opus, Sonnet… for a model's own window
	Used    float64   `json:"used_percent"`
	Share   float64   `json:"share_percent"`
	ResetAt time.Time `json:"reset_at,omitzero"`
}

// QuotaWindow is one limit of an account.
type QuotaWindow struct {
	Kind        string    `json:"kind"`            // 5h | day | week | month | balance
	Scope       string    `json:"scope,omitempty"` // what it limits, when not everything: Opus, Sonnet…
	UsedPercent float64   `json:"used_percent"`
	ResetAt     time.Time `json:"reset_at,omitzero"`
	Used        float64   `json:"used,omitempty"`
	Limit       float64   `json:"limit,omitempty"`
	Balance     float64   `json:"balance,omitempty"`
	Currency    string    `json:"currency,omitempty"`
}

// Group is a routing group of the gateway.
type Group struct {
	ID       string   `json:"id"`
	Strategy string   `json:"strategy"`
	Models   []string `json:"models"`
	// Tiers make the group route by difficulty (internal/config.Tiers).
	Tiers *Tiers `json:"tiers,omitempty"`
	// Fallback is tried after every member is used up or failing.
	Fallback string `json:"fallback,omitempty"`
	// Auto: an automatic group's pin, kept in front of its ranking.
	Auto bool `json:"auto,omitempty"`
	// AllowScarce opts an automatic group into ultra-scarce top-tier models.
	AllowScarce bool `json:"allow_scarce,omitempty"`
	// CrossVendor disables Harness Affinity for this group.
	CrossVendor bool `json:"cross_vendor,omitempty"`
	// Slots are the candidates as model + account, in order (Account ""
	// is any account of the model); Models is then their refs.
	Slots []GroupSlot `json:"seats,omitempty"`
	// SwitchBelow: move on from an account with less than this percent
	// left; SwitchAfter: after this many errors in a row (0: off).
	SwitchBelow int `json:"switch_below,omitempty"`
	SwitchAfter int `json:"switch_after,omitempty"`
	// DefaultFor: who asking group/auto gets this group: "lead",
	// "teammates", "titles" (titles and summaries).
	DefaultFor []string `json:"default_for,omitempty"`
	// Automatic: one of the gateway's automatic groups (auto, best,
	// balanced, fast), computed from the pool; Customised: the person
	// pinned a model or tier of it, which reset undoes.
	Automatic  bool `json:"automatic,omitempty"`
	Customised bool `json:"customised,omitempty"`
	// Picks are what the group serves first now, by tier for a
	// difficulty-routed group (light, standard, heavy), else under "".
	Picks map[string]string `json:"picks,omitempty"`
	// TierFallback: per tier, what serves it when it is not the tier's own
	// ref (one that serves nothing now); English.
	TierFallback map[string]string `json:"tier_fallback,omitempty"`
}

// Tiers are a difficulty-routed group's refs per tier ("group/<id>" or
// "provider/model"); HeavyTokens is the context size that alone counts
// as heavy (0: the gateway's default).
type Tiers struct {
	Light       string `json:"light,omitempty"`
	Standard    string `json:"standard,omitempty"`
	Heavy       string `json:"heavy,omitempty"`
	HeavyTokens int    `json:"heavy_tokens,omitempty"`
}

// RouteEntry is one routing decision of the gateway.
type RouteEntry struct {
	Time    time.Time `json:"time"`
	Model   string    `json:"model"`
	Group   string    `json:"group,omitempty"`
	Account string    `json:"account"`
	Icon    string    `json:"icon"`
	Reason  string    `json:"reason"`
	Status  int       `json:"status"`
	Latency int       `json:"latency_ms"`
	// Tier is the difficulty a tiered group scored the request (light,
	// standard, heavy), with why.
	Tier       string `json:"tier,omitempty"`
	TierReason string `json:"tier_reason,omitempty"`
	// Decision says in plain words why a request through an automatic
	// group went where it went.
	Decision string `json:"decision,omitempty"`
	// Mask is the masked key of an API-key account that Account names by
	// its provider.
	Mask string `json:"mask,omitempty"`
	// Session is the Paddock session that asked; Provider, Upstream and
	// AccountID where it went (Account is the label shown).
	Session   string  `json:"session,omitempty"`
	Provider  string  `json:"provider,omitempty"`
	Upstream  string  `json:"upstream,omitempty"`
	AccountID string  `json:"account_id,omitempty"`
	Tokens    int64   `json:"tokens,omitempty"`
	CostUSD   float64 `json:"cost_usd,omitempty"`
	// Split is Tokens' input as the prompt cache split it, and its output.
	Split TokenSplit `json:"split,omitzero"`
	// Reason, TierReason and Decision as the gateway's codes, for the
	// page to say in the UI language (nil from a gateway that sends none).
	ReasonCodes  []ReasonCode  `json:"reason_codes,omitempty"`
	TierCodes    []ReasonCode  `json:"tier_codes,omitempty"`
	DecisionCode *DecisionCode `json:"decision_code,omitempty"`
}

// ReasonCode is one of the gateway's reasons as a code with its
// parameters (internal/gateway/reasons.go).
type ReasonCode struct {
	Code string   `json:"code"`
	Args []string `json:"args,omitempty"`
}

// Arg is the i-th parameter, "" when there is none.
func (c ReasonCode) Arg(i int) string {
	if i < len(c.Args) {
		return c.Args[i]
	}
	return ""
}

// DecisionCode is an automatic group's decision as codes: the automatic
// group it was routed as, the model and account it went to, and why that
// account.
type DecisionCode struct {
	Group   string     `json:"group"`
	Model   string     `json:"model"`
	Account string     `json:"account,omitempty"`
	Why     ReasonCode `json:"why"`
}

// GroupSlot is one candidate of a group: a model ref and, optionally, one
// account (its id within the provider) of that model's provider.
type GroupSlot struct {
	Ref     string `json:"ref"`
	Account string `json:"account,omitempty"`
}

// BillsPlan: the account bills by plan (the gateway's billing kind
// "plan": a subscription or a coding plan), which is what the Hub counts
// as a subscription for the Secretary Bot. A gateway older than the
// billing kind: the quota page's categories that bill so.
func (a Account) BillsPlan() bool {
	if a.Billing != "" {
		return a.Billing == "plan"
	}
	return a.Category == "subscription" || a.Category == "coding-plan"
}
