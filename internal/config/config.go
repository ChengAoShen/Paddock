// Package config loads Paddock's gateway configuration.
//
// The file is gateway.json in Paddock's home (Home: $PADDOCK_HOME, else
// ~/.paddock). A missing file means the defaults: the
// sign-ins of the agent programs on this machine (Codex, Copilot, Claude
// Code, Antigravity, Gemini CLI, Grok) are discovered automatically.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"paddock/internal/pricing"
)

// Config is the gateway configuration.
type Config struct {
	// Listen is the address the gateway binds, default 127.0.0.1:3535.
	Listen string `json:"listen,omitempty"`
	// Discover turns on reading the agents' own sign-ins (Codex, Copilot).
	// Nil means on.
	Discover *bool `json:"discover,omitempty"`
	// Providers adds providers by key or extra subscription homes.
	Providers []Provider `json:"providers,omitempty"`
	// Groups are routing groups: an ordered list of provider/model refs.
	Groups []Group `json:"groups,omitempty"`
	// Aliases map a model name an agent asks for to a ref or group,
	// e.g. "claude-sonnet-5-5": "group/coding".
	Aliases map[string]string `json:"aliases,omitempty"`
	// Sticky keeps a conversation on the account that answered it, so the
	// vendor's prompt cache holds. Nil means on.
	Sticky *bool `json:"sticky,omitempty"`
	// Failover is what happens when an account fails: "on" (default) tries
	// the next account, then the group's next model or provider; "quota"
	// moves on only when the account is out of quota or rate limited;
	// "off" never switches: the error reaches the agent. A provider's own
	// Failover overrides it.
	// Strategies order a provider's accounts by its id, for providers
	// found on their own as well (see Group.Strategy); a provider's own
	// Strategy wins.
	Strategies map[string]string `json:"strategies,omitempty"`
	Failover   string            `json:"failover,omitempty"`
	// Accounts are the person's own settings for single accounts of the
	// pool, by "provider/account" id (the Quotas page's account details):
	// paused, used first or last, when the plan renews.
	Accounts map[string]AccountPrefs `json:"accounts,omitempty"`
	// Prices override or add to the built-in price table, by model name
	// (a prefix matches longer names): {"glm-5.4": {"currency": "USD",
	// "input": 1.4, "output": 4.4}}, per million tokens.
	Prices map[string]pricing.Price `json:"prices,omitempty"`
	// CNYPerUSD converts costs between currencies; default 7.2.
	CNYPerUSD float64 `json:"cny_per_usd,omitempty"`
	// Mask swaps secrets in outbound requests for placeholders.
	Mask *Mask `json:"mask,omitempty"`
	// Warmup starts subscriptions' rolling windows at chosen times.
	Warmup *Warmup `json:"warmup,omitempty"`
	// Claude configures the Claude subscription bridge.
	Claude *Claude `json:"claude,omitempty"`
	// OwnLogins says, by kind ("claude", "codex", "antigravity",
	// "gemini-cli", "grok", "copilot"), whether the program's own sign-in
	// on this machine (the user's own Claude Code login, agy's, an
	// editor's Copilot...) is in the pool; a kind not named is (one list
	// of accounts since 0.0.22: the own login is its "本机登录" row), one
	// set false is kept out.
	OwnLogins map[string]bool `json:"own_logins,omitempty"`
	// DirectStay names the vendors ("claude", "codex") whose direct
	// sessions stay on their account when it runs out, and wait for it,
	// rather than move to the next one (the Quotas page's 用完自动换下一个,
	// on unless named here).
	DirectStay map[string]bool `json:"direct_stay,omitempty"`
}

// OwnLoginPooled: the agent kind's own default sign-in is in the pool.
// It is, unless kept out: since 0.0.22 there is one list of accounts, and
// the own login is a row of it ("本机登录"), used by direct sessions and
// the gateway alike.
func (c *Config) OwnLoginPooled(kind string) bool {
	v, set := c.OwnLogins[kind]
	return !set || v
}

// Claude configures how the Claude subscription bridge runs Claude Code.
type Claude struct {
	// Mode is "interactive" (the default: Claude Code's TUI driven in a
	// terminal, which Anthropic counts at about half the plan allowance of
	// -p) or "print" (claude -p). An account whose interactive mode fails
	// to start falls back to print mode for a while, logged.
	Mode string `json:"mode,omitempty"`
}

// ClaudeMode is the configured mode of the Claude bridge, "" for the
// default (interactive).
func (c *Config) ClaudeMode() string {
	if c.Claude == nil {
		return ""
	}
	return c.Claude.Mode
}

// Warmup sends each subscription account one tiny request at the given
// times of day, so its 5-hour window starts then (and renews, say, by
// lunch). An account whose 5-hour window is already running is left alone.
type Warmup struct {
	// Times are "HH:MM" in Zone (default the machine's local time).
	Times []string `json:"times"`
	// Zone is an IANA time zone, e.g. "Asia/Shanghai".
	Zone string `json:"zone,omitempty"`
	// Providers limits warm-up to these provider ids; empty means every
	// provider that can warm up (claude, codex).
	Providers []string `json:"providers,omitempty"`
}

// MaskOn: privacy masking is on (Settings › Privacy). Off unless the
// settings say "mask": {"enabled": true}, as in Magpie.
func (c *Config) MaskOn() bool { return c.Mask != nil && c.Mask.Enabled }

// Mask is the privacy masking setting. Off unless Enabled.
type Mask struct {
	Enabled bool `json:"enabled"`
	// Emails masks email addresses too (secrets are always masked when on).
	Emails bool `json:"emails,omitempty"`
	// Words are the user's own strings to mask: names, codenames, hosts.
	Words []string `json:"words,omitempty"`
}

// UnmarshalJSON accepts both {"enabled": true, ...} and the bare bool
// (true = enabled, false = off).
func (m *Mask) UnmarshalJSON(b []byte) error {
	var on bool
	if err := json.Unmarshal(b, &on); err == nil {
		*m = Mask{Enabled: on}
		return nil
	}
	type plain Mask
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return fmt.Errorf(`"mask" is true, false or {"enabled": true}: %w`, err)
	}
	*m = Mask(p)
	return nil
}

// AccountPrefs are the person's settings for one account of the pool.
type AccountPrefs struct {
	// Paused keeps the gateway off the account until it is resumed; the
	// account stays signed in and its usage is still read.
	Paused bool `json:"paused,omitempty"`
	// PausedUntil, on a paused account, is when it is used again by itself
	// (magpie's OffUntil: paused for 1 hour, a day, 7 or 30 days); zero is
	// paused until resumed.
	PausedUntil time.Time `json:"paused_until,omitzero"`
	// Priority is "first" (used before the provider's other accounts),
	// "last" (only after them) or "" (normal). It orders an account among
	// its own provider's accounts for one model, after the strategy; it
	// never reorders a group's models.
	Priority string `json:"priority,omitempty"`
	// Renews is the day the paid plan renews, YYYY-MM-DD, as the person
	// entered it (no vendor tells it).
	Renews string `json:"renews,omitempty"`
}

// Zero: nothing is set.
func (a AccountPrefs) Zero() bool { return a == AccountPrefs{} }

// PausedAt says the account is paused at now: paused with no time, or
// with a time not yet reached.
func (a AccountPrefs) PausedAt(now time.Time) bool {
	return a.Paused && (a.PausedUntil.IsZero() || now.Before(a.PausedUntil))
}

// Valid says what is wrong with a, nil when nothing.
func (a AccountPrefs) Valid() error {
	switch a.Priority {
	case "", "first", "last":
	default:
		return fmt.Errorf("priority is first, last or empty, not %q", a.Priority)
	}
	if a.Renews != "" {
		if _, err := time.Parse("2006-01-02", a.Renews); err != nil {
			return fmt.Errorf("renews is a date, YYYY-MM-DD: %q", a.Renews)
		}
	}
	return nil
}

// Provider is one source of models.
type Provider struct {
	ID string `json:"id"`
	// Failover overrides the gateway's Failover for this provider's
	// accounts ("on", "quota", "off"; "" = the gateway's).
	Failover string `json:"failover,omitempty"`
	// Preset names a built-in vendor (see `paddock presets`); with it only
	// keys are needed. Plan picks one of the preset's plans or regions.
	Preset string `json:"preset,omitempty"`
	Plan   string `json:"plan,omitempty"`
	// Kind: anthropic | openai-chat | openai-responses | codex | copilot |
	// claude | antigravity | gemini-cli | grok.
	// Not needed with a preset.
	Kind    string `json:"kind,omitempty"`
	BaseURL string `json:"base_url,omitempty"`
	// Endpoints gives a custom vendor several base URLs, by format:
	// {"anthropic": "...", "responses": "...", "chat": "..."}.
	Endpoints map[string]string `json:"endpoints,omitempty"`
	Keys      []string          `json:"keys,omitempty"`
	// Models this provider serves; empty means it is asked (where it can be).
	Models []string `json:"models,omitempty"`
	// Homes are the sign-in homes, one account each: CODEX_HOME
	// directories (codex), CLAUDE_CONFIG_DIR directories (claude; "" or
	// "~/.claude" is Claude Code's default home), GROK_HOME directories
	// (grok), or credential files (gemini-cli: oauth_creds.json,
	// antigravity: the token file agy writes where it has no keyring).
	Homes []string `json:"homes,omitempty"`
	// Binary is the agent executable a subscription is driven through
	// (claude: the Claude Code binary; default found on PATH).
	Binary string `json:"binary,omitempty"`
	// MaxRuns bounds how many agent processes the subscription runs at once
	// (claude; default from the machine's memory, claudebridge.DefaultMaxRuns:
	// 25 on a 16 GB machine). A request past it waits in line.
	MaxRuns int `json:"max_runs,omitempty"`
	// Mode is how a claude provider runs Claude Code: "interactive" or
	// "print"; empty takes the top-level "claude": {"mode"}.
	Mode string `json:"mode,omitempty"`
	// Project is the Google Cloud project for a gemini-cli sign-in that
	// needs one (Code Assist Standard / Enterprise).
	Project string `json:"project,omitempty"`
	// Headers are extra request headers sent upstream.
	Headers map[string]string `json:"headers,omitempty"`
	// Proxy is the outbound proxy for this provider: an http://, https://
	// or socks5:// URL, or "direct" to ignore the environment's proxy.
	// Empty uses HTTPS_PROXY and friends.
	Proxy string `json:"proxy,omitempty"`
	// Strategy orders this provider's accounts (see Group.Strategy).
	Strategy string `json:"strategy,omitempty"`
	// Disabled turns the provider off without deleting it.
	Disabled bool `json:"disabled,omitempty"`
}

// Group is a routing group.
type Group struct {
	ID string `json:"id"`
	// Models are refs in order of preference: "provider/model".
	Models []string `json:"models"`
	// Strategy orders the members' accounts for each request:
	//   smart  (default) the one whose window resets soonest first
	//   order  as listed; the next only when the one before can't serve
	//   rotate each in turn, round-robin
	//   usage  the least used (by its fullest window) first
	//   pace   the most allowance left per hour until its reset first, so
	//          every window lasts until it renews
	//   cheap  the cheapest first: subscriptions (already paid for) before
	//          pay-as-you-go, each by the model's list price
	Strategy string `json:"strategy,omitempty"`
	// Tiers make the group route by difficulty (按难度路由): each request
	// is scored light, standard or heavy and sent to that tier's ref.
	// Models, when set, serve a tier left empty.
	Tiers *Tiers `json:"tiers,omitempty"`
	// Fallback is a group ("group/<id>") or model ref tried only after
	// every member is used up, resting or failing.
	Fallback string `json:"fallback,omitempty"`
	// Auto marks an automatic group's customisation (group/best, fast,
	// balanced): Models are pinned in front of the automatic ranking,
	// which stays behind them, instead of replacing it.
	Auto bool `json:"auto,omitempty"`
	// AllowScarce opts an automatic group (group/auto, group/balanced) into
	// considering ultra-scarce top-tier models (fable, mythos, astra). Off by
	// default so automatic routing never silently burns tight weekly caps.
	AllowScarce bool `json:"allow_scarce,omitempty"`
	// CrossVendor turns off Harness Affinity for this group, letting
	// cross-vendor models rank equally with the calling agent's native family.
	CrossVendor bool `json:"cross_vendor,omitempty"`
	// Slots, when set, are the group's candidates as model + account, in
	// order (the Routing page's drawer): a slot with an Account limits its
	// model to that account in this group; one without takes every
	// account of the model. Models is then the slots' refs, in order.
	Slots []GroupSlot `json:"seats,omitempty"`
	// SwitchBelow moves an account to the back of the group once less
	// than this percent of its allowance is left (0: only when used up).
	SwitchBelow int `json:"switch_below,omitempty"`
	// SwitchAfter moves an account to the back of the group after this
	// many errors in a row, until it serves again (0: never by count).
	SwitchAfter int `json:"switch_after,omitempty"`
	// DefaultFor names who the group serves when they ask for group/auto
	// ("let Paddock pick"): DefaultLead, DefaultTeammates, DefaultTitles.
	// One group at most is the default for each.
	DefaultFor []string `json:"default_for,omitempty"`
}

// GroupSlot is one candidate of a group: a model ref ("provider/model")
// and, optionally, one account of that provider.
type GroupSlot struct {
	Ref     string `json:"ref"`
	Account string `json:"account,omitempty"`
}

// Who a group can be the default for (Group.DefaultFor).
const (
	DefaultLead      = "lead"      // a team's lead
	DefaultTeammates = "teammates" // a team's other members
	DefaultTitles    = "titles"    // titles, summaries and other housekeeping requests
)

// DefaultRoles are Group.DefaultFor's values, in the order shown.
var DefaultRoles = []string{DefaultLead, DefaultTeammates, DefaultTitles}

// Tiers are a difficulty-routed group's destinations, each a ref
// ("group/<id>" or "provider/model"); an empty tier falls back to the
// group's Models, else to standard.
type Tiers struct {
	Light    string `json:"light,omitempty"`
	Standard string `json:"standard,omitempty"`
	Heavy    string `json:"heavy,omitempty"`
	// HeavyTokens is the context size (approximate tokens) that alone
	// makes a request heavy; default 60000.
	HeavyTokens int `json:"heavy_tokens,omitempty"`
}

// Ref is the ref for tier "light", "standard" or "heavy".
func (t *Tiers) Ref(tier string) string {
	if t == nil {
		return ""
	}
	switch tier {
	case "light":
		return t.Light
	case "heavy":
		return t.Heavy
	}
	return t.Standard
}

// Path is the config file's path.
func Path() string { return filepath.Join(Home(), "gateway.json") }

// Load reads path; a missing file yields the defaults.
func Load(path string) (*Config, error) {
	c := &Config{}
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(b, c); err != nil {
			return nil, err
		}
	}
	if c.Listen == "" {
		c.Listen = "127.0.0.1:3535"
	}
	return c, nil
}

// StickyOn reports whether session stickiness is on.
func (c *Config) StickyOn() bool { return c.Sticky == nil || *c.Sticky }

// DiscoverOn reports whether sign-in discovery is on.
func (c *Config) DiscoverOn() bool { return c.Discover == nil || *c.Discover }
