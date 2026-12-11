package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
	"paddock/internal/modelinfo"
	"paddock/internal/pool"
)

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

// keyAuth signs with a static API key.
type keyAuth struct{ key string }

func (k keyAuth) Apply(_ context.Context, h http.Header) error {
	h.Set("Authorization", "Bearer "+k.key)
	return nil
}

func (k keyAuth) Refresh(context.Context) error { return fmt.Errorf("API key refused") }

// KeyProvider is a provider reached with API keys. It may expose several
// endpoints, one per wire format; the gateway picks the agent's own format
// when there is one, so the request needs no translation.
type KeyProvider struct {
	id        string
	kind      string
	preset    string
	planID    string
	billKind  pool.BillingKind
	endpoints map[Format]string // base URL per format
	order     []Format
	headers   map[string]string
	accts     []*Account
	client    *http.Client
	quota     quotaSource // how the vendor tells what is left, if it can

	mu       sync.Mutex
	models   []string
	windows  map[string]int // as the vendor's /models reports them
	fixed    bool
	listedAt time.Time
	gone     map[string]bool // answered 404 and missing from the list read then (Recheck)
}

// modelsTTL is how long the vendor's model list is kept.
const modelsTTL = 10 * time.Minute

// Recheck reads the vendor's model list again, now, after it answered a
// request for model 404, and reports whether model is gone from it; it
// is then left out (Gone) until a listing has it again. A list from
// config or a preset is not the vendor's: nothing is rechecked.
func (p *KeyProvider) Recheck(ctx context.Context, model string) bool {
	p.mu.Lock()
	if p.fixed {
		p.mu.Unlock()
		return false
	}
	defer p.mu.Unlock()
	p.listedAt = time.Now()
	if !p.listLocked(ctx) || slices.Contains(p.models, model) {
		return false // there, or the list could not be read
	}
	if p.gone == nil {
		p.gone = map[string]bool{}
	}
	p.gone[model] = true
	return true
}

// Gone reports whether model was found gone by Recheck and no listing
// since has it.
func (p *KeyProvider) Gone(model string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.gone[model] {
		return false
	}
	if slices.Contains(p.models, model) {
		delete(p.gone, model)
		return false
	}
	return true
}

// ModelInfo is the window the vendor's own /models reports for model, for
// a vendor that reports one (context_length: OpenRouter, Moonshot;
// context_window: others).
func (p *KeyProvider) ModelInfo(model string) (modelinfo.Info, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	w, ok := p.windows[model]
	return modelinfo.Info{Window: w}, ok && w > 0
}

// NewKeyProvider builds a provider from config: from a preset (and plan), or
// from a kind and base URL.
func NewKeyProvider(c config.Provider) (*KeyProvider, error) {
	p := &KeyProvider{id: c.ID, kind: c.Kind, preset: c.Preset, planID: c.Plan, billKind: pool.BillingPayg, endpoints: map[Format]string{}, headers: c.Headers}
	client, err := ClientFor(c.Proxy)
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", c.ID, err)
	}
	p.client = client
	base := strings.TrimRight(c.BaseURL, "/")
	var models []string
	if c.Preset != "" {
		pr, ok := PresetByID(c.Preset)
		if !ok {
			return nil, fmt.Errorf("provider %s: unknown preset %q", c.ID, c.Preset)
		}
		pl, ok := pr.PlanByID(c.Plan)
		if !ok {
			return nil, fmt.Errorf("provider %s: preset %s has no plan %q", c.ID, c.Preset, c.Plan)
		}
		p.planID = pl.ID
		if pl.Kind != "" {
			p.billKind = pool.BillingKind(pl.Kind)
		}
		set := func(f Format, u string) {
			if u != "" {
				p.endpoints[f] = u
			}
		}
		set(Anthropic, pl.Anthropic)
		set(Responses, pl.Responses)
		set(Chat, pl.Chat)
		// Endpoints given beside a preset replace its plan's, by format.
		for k, u := range c.Endpoints {
			set(Format(k), strings.TrimRight(u, "/"))
		}
		models = pl.Models
		if p.kind == "" {
			p.kind = "preset"
		}
	} else if len(c.Endpoints) > 0 {
		for k, u := range c.Endpoints {
			p.endpoints[Format(k)] = strings.TrimRight(u, "/")
		}
		if p.kind == "" {
			p.kind = "custom"
		}
	} else {
		switch c.Kind {
		case "anthropic":
			if base == "" {
				base = "https://api.anthropic.com"
			}
			p.endpoints[Anthropic] = base
		case "openai-chat":
			if base == "" {
				base = "https://api.openai.com/v1"
			}
			p.endpoints[Chat] = base
		case "openai-responses":
			if base == "" {
				base = "https://api.openai.com/v1"
			}
			p.endpoints[Responses] = base
		default:
			return nil, fmt.Errorf("provider %s: unknown kind %q", c.ID, c.Kind)
		}
	}
	for _, f := range []Format{Anthropic, Responses, Chat} {
		if _, ok := p.endpoints[f]; ok {
			p.order = append(p.order, f)
		}
	}
	if len(c.Keys) == 0 {
		if pr, _ := PresetByID(c.Preset); !pr.NoKey {
			return nil, fmt.Errorf("provider %s: no keys", c.ID)
		}
		c.Keys = []string{"local"}
	}
	for i, k := range c.Keys {
		k = strings.TrimSpace(k)
		p.accts = append(p.accts, &Account{ID: fmt.Sprintf("key%d", i+1), Label: keyTail(k), Auth: keyAuth{key: k}})
	}
	if len(c.Models) > 0 {
		models = c.Models
	}
	if len(models) > 0 {
		p.models, p.fixed = models, true
	}
	p.quota = quotaFor(p.preset, p.endpoints)
	return p, nil
}

func keyTail(k string) string {
	if len(k) <= 8 {
		return "…"
	}
	return "…" + k[len(k)-4:]
}

func (p *KeyProvider) ID() string              { return p.id }
func (p *KeyProvider) Kind() string            { return p.kind }
func (p *KeyProvider) Accounts() []*Account    { return p.accts }
func (p *KeyProvider) Formats(string) []Format { return p.order }
func (p *KeyProvider) Client() *http.Client    { return p.client }
func (p *KeyProvider) Billing() pool.BillingInfo {
	return pool.BillingInfo{Kind: p.billKind, Preset: p.preset, Plan: p.planID}
}

func (p *KeyProvider) url(f Format) string {
	base := p.endpoints[f]
	switch f {
	case Anthropic:
		if strings.HasSuffix(base, "/v1") {
			return base + "/messages"
		}
		return base + "/v1/messages"
	case Chat:
		return base + "/chat/completions"
	}
	return base + "/responses"
}

func (p *KeyProvider) Build(ctx context.Context, a *Account, r Request) (*http.Request, error) {
	f := r.Format
	if _, ok := p.endpoints[f]; !ok {
		f = p.order[0]
	}
	req, err := newReq(ctx, p.url(f), r.Body)
	if err != nil {
		return nil, err
	}
	if err := a.Auth.Apply(ctx, req.Header); err != nil {
		return nil, err
	}
	if f == Anthropic {
		// Anthropic itself wants x-api-key; compatible vendors take either.
		req.Header.Set("x-api-key", a.Auth.(keyAuth).key)
		if strings.Contains(p.endpoints[f], "api.anthropic.com") {
			req.Header.Del("Authorization")
		}
		req.Header.Set("anthropic-version", "2023-06-01")
		if r.Inbound != nil {
			if b := r.Inbound.Header.Get("anthropic-beta"); b != "" {
				req.Header.Set("anthropic-beta", b)
			}
		}
	}
	for k, v := range p.headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

func (p *KeyProvider) Observe(*Account, *http.Response) {}

// Models returns the configured or preset list, else asks the vendor's /models.
func (p *KeyProvider) Models(ctx context.Context) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fixed || time.Since(p.listedAt) < modelsTTL {
		return p.models
	}
	p.listedAt = time.Now()
	p.listLocked(ctx)
	return p.models
}

// listLocked reads the vendor's /models into models, and reports whether
// it could.
func (p *KeyProvider) listLocked(ctx context.Context) bool {
	var url string
	f := p.order[len(p.order)-1] // Chat or Responses bases list models; prefer them
	switch base := p.endpoints[f]; f {
	case Anthropic:
		url = base + "/v1/models"
		if strings.HasSuffix(base, "/v1") {
			url = base + "/models"
		}
	default:
		url = base + "/models"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	_ = p.accts[0].Auth.Apply(ctx, req.Header)
	if f == Anthropic {
		req.Header.Set("anthropic-version", "2023-06-01")
		req.Header.Set("x-api-key", p.accts[0].Auth.(keyAuth).key)
	}
	for k, v := range p.headers {
		req.Header.Set(k, v)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var list struct {
		Data []struct {
			ID     string `json:"id"`
			Length int    `json:"context_length"`
			Window int    `json:"context_window"`
		} `json:"data"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&list) != nil {
		return false
	}
	p.models = nil // a new list: callers may hold the old one
	p.windows = map[string]int{}
	for _, m := range list.Data {
		p.models = append(p.models, m.ID)
		if w := max(m.Length, m.Window); w > 0 {
			p.windows[m.ID] = w
		}
	}
	return true
}
