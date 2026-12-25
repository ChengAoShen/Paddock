// Package providers holds the upstreams the gateway can send a request to:
// API-key providers (Anthropic, OpenAI Chat and Responses compatible) and
// subscriptions read from the agents' own sign-ins (ChatGPT via Codex,
// GitHub Copilot, Claude via Claude Code, Google via Antigravity and
// Gemini CLI, Grok Build).
package providers

import (
	"context"
	"net/http"
	"sync"

	"paddock/internal/modelinfo"
	"paddock/internal/netproxy"
	"paddock/internal/pool"
)

// Format is a wire format.
type Format string

const (
	Anthropic Format = "anthropic"
	Chat      Format = "chat"
	Responses Format = "responses"
	// Gemini is generateContent: agents speak it to the gateway, and
	// Google's Code Assist (Antigravity, Gemini CLI sign-ins) is sent it.
	Gemini Format = "gemini"
)

// Account is one credential of a provider.
type Account struct {
	ID    string // stable within the provider
	Label string // shown to people: an email, a key's tail
	State pool.State
	Auth  Auth

	mu     sync.Mutex
	plan   string   // subscription tier; quota polls update it while status reads it
	legacy []string // ids it had when accounts were told apart by where they were signed in
}

// Legacy are the ids saved state may still know the account by: those
// of the homes (or tokens) it is signed in at, as ids were made before
// accounts were told apart by who they are (0.0.7). The gateway moves
// what it saved under them to the account (LoadState).
func (a *Account) Legacy() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.legacy
}

func (a *Account) setLegacy(ids []string) {
	a.mu.Lock()
	a.legacy = ids
	a.mu.Unlock()
}

// newAccount is an account whose id is made of who it is (key), known
// before by the legacy ids.
func newAccount(id, label string, auth Auth, legacy ...string) *Account {
	return &Account{ID: id, Label: label, Auth: auth, legacy: legacy}
}

// Plan reports the account's subscription tier, if known.
func (a *Account) Plan() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.plan
}

// SetPlan records the account's subscription tier.
func (a *Account) SetPlan(plan string) {
	a.mu.Lock()
	a.plan = plan
	a.mu.Unlock()
}

// PoolState lets pool.OrderFor sort accounts.
func (a *Account) PoolState() *pool.State { return &a.State }

// Auth signs requests for one account.
type Auth interface {
	// Apply sets the request's credentials, refreshing them first if they
	// are about to expire.
	Apply(ctx context.Context, h http.Header) error
	// Refresh is called after a 401; an error means the sign-in is gone.
	Refresh(ctx context.Context) error
}

// Request describes one upstream call.
type Request struct {
	Model    string
	Format   Format
	Body     []byte
	Inbound  *http.Request // the agent's request, for headers worth keeping
	UserTurn bool          // the last message is the person's, not a tool result
	Images   bool
	Session  string // conversation key, for upstream prompt caching
	// What the agent asked of the model beyond the model itself, in one
	// notion for every vendor; each provider says it its own way, and
	// notes (Note) what the account it is sent to cannot do.
	//
	// Long: the 1M-token context window (a model id ending in [1m], or
	// Anthropic's context-1m beta).
	Long bool
	// Speed is "fast" for the vendor's faster, dearer serving (Claude's
	// fast mode, OpenAI's priority tier), "" for the standard.
	Speed string
	// Effort is the reasoning effort asked, in the agent's own words
	// (low, medium, high, xhigh, max, Codex's ultra...); "" for the
	// model's default.
	Effort string
}

// SpeedFast is Request.Speed for fast serving.
const SpeedFast = "fast"

// Notes collects what a provider did otherwise than the request asked (a
// 1M context or fast mode the account's plan does not offer), so the
// routing log and the session say so rather than nothing.
type Notes struct {
	mu sync.Mutex
	l  []string
}

type notesKey struct{}

// WithNotes is ctx carrying n, for Note.
func WithNotes(ctx context.Context, n *Notes) context.Context {
	return context.WithValue(ctx, notesKey{}, n)
}

// Note adds msg to the notes ctx carries (none: it is dropped).
func Note(ctx context.Context, msg string) {
	n, _ := ctx.Value(notesKey{}).(*Notes)
	if n == nil || msg == "" {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, m := range n.l {
		if m == msg {
			return
		}
	}
	n.l = append(n.l, msg)
}

// List is the notes so far.
func (n *Notes) List() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.l...)
}

// Caps is what an account's plan offers beyond its models, as far as
// Paddock knows it: the models whose 1M context the plan includes, those
// it offers only on usage credits, and the models fast mode is offered
// for (Claude's on usage credits alone).
type Caps struct {
	// Models are those the account may use, where accounts differ.
	Models      []string `json:"models,omitempty"`
	Long        []string `json:"long,omitempty"`
	LongCredits []string `json:"long_credits,omitempty"`
	Fast        []string `json:"fast,omitempty"`
	// FastNote qualifies Fast (a Team plan's owner must turn it on).
	FastNote string `json:"fast_note,omitempty"`
}

// Capable is a provider that can say what an account's plan offers.
type Capable interface {
	Caps(a *Account) Caps
}

// LongLister is a provider whose accounts offer some models' 1M-context
// variants (model[1m]) beside the models: the gateway's model list shows
// them, so agents' pickers offer them.
type LongLister interface {
	LongModels(ctx context.Context) []string
}

// Informer is a provider whose own model listing reports some of a
// model's facts (its window, reply limit, efforts, images): they come
// before modelinfo's tables.
type Informer interface {
	ModelInfo(model string) (modelinfo.Info, bool)
}

// Rechecker is a provider whose model list is the vendor's, kept a while:
// when the vendor answers a request for a model 404, Recheck reads the
// list again now and reports whether the model is gone from it; Gone
// says so until a listing has it again.
type Rechecker interface {
	Recheck(ctx context.Context, model string) bool
	Gone(model string) bool
}

// Biller reports how a provider's accounts are billed (periodic plan,
// free quota, pay-as-you-go API, or local server) and which preset/plan
// discount schedule applies.
type Biller interface {
	Billing() pool.BillingInfo
}

// Provider is a source of models.
type Provider interface {
	ID() string
	Kind() string
	Accounts() []*Account
	// Models lists the models this provider serves.
	Models(ctx context.Context) []string
	// Formats are the wire formats the provider accepts for a model, best first.
	Formats(model string) []Format
	// Build makes the upstream HTTP request for one account.
	Build(ctx context.Context, a *Account, r Request) (*http.Request, error)
	// Observe reads limit information from a response.
	Observe(a *Account, resp *http.Response)
}

// ModelInfo is a model as listed to agents.
type ModelInfo struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
}

func newReq(ctx context.Context, url string, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytesReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	return req, nil
}

// HTTPClient is shared by every provider. No overall timeout: streams are long.
// It follows this machine's proxy setting (netproxy); a provider's own
// "proxy" gets its own client (ClientFor).
var HTTPClient = streamClient(netproxy.Proxy)
