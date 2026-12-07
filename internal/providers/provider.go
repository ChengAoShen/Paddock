// Package providers holds the upstreams the gateway can send a request to:
// API-key providers (Anthropic, OpenAI Chat and Responses compatible) and
// subscriptions read from the agents' own sign-ins (ChatGPT via Codex,
// GitHub Copilot).
package providers

import (
	"context"
	"net/http"
	"sync"
	"time"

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

	mu   sync.Mutex
	plan string // subscription tier; quota polls update it while status reads it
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

// PoolState lets pool.Order sort accounts.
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
var HTTPClient = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	MaxIdleConnsPerHost:   16,
	IdleConnTimeout:       90 * time.Second,
	ResponseHeaderTimeout: 5 * time.Minute,
	ForceAttemptHTTP2:     true,
}}
