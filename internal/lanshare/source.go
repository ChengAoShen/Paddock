package lanshare

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/pool"
	"paddock/internal/providers"
)

// SourcesFile lists, on a borrowing machine, the Hubs whose pool it uses:
// who they are and how to reach them, never a credential of theirs (it has
// none: its own device key, in device.json, is what it is known by).
const SourcesFile = "poolsources.json"

// Source is another machine's Hub whose pool this one uses.
type Source struct {
	HubID    string    `json:"hub_id"`
	Name     string    `json:"name"`
	HubKey   string    `json:"hub_key"`
	Addrs    []string  `json:"addrs"`
	DeviceID string    `json:"device_id"` // this machine, as that Hub knows it
	PairedAt time.Time `json:"paired_at"`
	// First: tried before this machine's own subscriptions; otherwise
	// after them (the default).
	First bool `json:"first,omitempty"`
}

// ID is the provider id the source has in this gateway: "lan-" and six
// letters of its Hub's key.
func (s Source) ID() string {
	sum := sha256.Sum256([]byte(s.HubID))
	return "lan-" + strings.ToLower(base32.StdEncoding.EncodeToString(sum[:])[:6])
}

// Hub is the source as a paired Hub, to connect to.
func (s Source) Hub() pairing.HubRecord {
	return pairing.HubRecord{ID: s.HubID, Name: s.Name, Key: s.HubKey, Addrs: s.Addrs, DeviceID: s.DeviceID,
		Perm: pairing.PermPool, PairedAt: s.PairedAt}
}

var sourcesMu sync.Mutex

// Sources reads the sources under home.
func Sources(home string) ([]Source, error) {
	sourcesMu.Lock()
	defer sourcesMu.Unlock()
	return readSources(home)
}

func readSources(home string) ([]Source, error) {
	var out []Source
	b, err := os.ReadFile(filepath.Join(home, SourcesFile))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return out, json.Unmarshal(b, &out)
}

// EditSources changes the sources under home.
func EditSources(home string, f func([]Source) []Source) error {
	sourcesMu.Lock()
	defer sourcesMu.Unlock()
	list, err := readSources(home)
	if err != nil {
		return err
	}
	list = f(list)
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(home, SourcesFile)
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// KindLAN is the providers' kind of a pool borrowed on the local network.
const KindLAN = "lan-pool"

// Provider is a source as a provider of this gateway: one account (the
// link to that Hub), its models those the Hub lists, a request sent in
// the agent's own wire format for the Hub's gateway to route.
type Provider struct {
	src    Source
	client *http.Client
	acct   *providers.Account

	mu       sync.Mutex
	models   []string
	listedAt time.Time
}

// modelsEvery is how long a source's model list is kept.
const modelsEvery = 10 * time.Minute

// NewProvider is src reached through rt (the paired link).
func NewProvider(src Source, rt http.RoundTripper) *Provider {
	return &Provider{src: src, client: &http.Client{Transport: rt},
		acct: &providers.Account{ID: src.DeviceID, Label: src.Name, Auth: noAuth{}}}
}

// Source is what the provider stands for.
func (p *Provider) Source() Source { return p.src }

func (p *Provider) ID() string                     { return p.src.ID() }
func (p *Provider) Kind() string                   { return KindLAN }
func (p *Provider) Accounts() []*providers.Account { return []*providers.Account{p.acct} }
func (p *Provider) Client() *http.Client           { return p.client }
func (p *Provider) Observe(*providers.Account, *http.Response) {
}

// Formats: the lending Hub's gateway takes every format and turns it
// into its account's, once; so the agent's own goes.
func (p *Provider) Formats(string) []providers.Format {
	return []providers.Format{providers.Anthropic, providers.Responses, providers.Chat}
}

// Models are the lending Hub's models (cached a while): each as it is
// there (provider/model, group/x) and each model also bare, so a request
// for a model by its name finds it here.
func (p *Provider) Models(ctx context.Context) []string {
	p.mu.Lock()
	if time.Since(p.listedAt) < modelsEvery || (p.models != nil && time.Since(p.listedAt) < time.Minute) {
		defer p.mu.Unlock()
		return p.models
	}
	p.mu.Unlock()
	list, err := p.list(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		p.models, p.listedAt = list, time.Now()
	} else if p.models == nil {
		p.listedAt = time.Now().Add(-modelsEvery + time.Minute) // try again in a minute
	}
	return p.models
}

func (p *Provider) list(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://pool/v1/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("%s: %s %s", p.src.Name, resp.Status, bytes.TrimSpace(b))
	}
	var l struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&l); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	add := func(m string) {
		if m != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	for _, d := range l.Data {
		add(d.ID)
		if pid, m, ok := strings.Cut(d.ID, "/"); ok && pid != "group" {
			add(m)
		}
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}

// paths are each format's route on the lending Hub's gateway.
var paths = map[providers.Format]string{
	providers.Anthropic: "/v1/messages",
	providers.Responses: "/v1/responses",
	providers.Chat:      "/v1/chat/completions",
}

// Build sends the request as the agent wrote it (the model the lending
// Hub knows it by), with the conversation's key for its prompt cache and
// the Anthropic headers that change what is asked; no credential.
func (p *Provider) Build(ctx context.Context, _ *providers.Account, r providers.Request) (*http.Request, error) {
	path, ok := paths[r.Format]
	if !ok {
		return nil, fmt.Errorf("%s: format %s not sent", p.src.Name, r.Format)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://pool"+path, bytes.NewReader(r.Body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if r.Session != "" {
		req.Header.Set("X-Session-Id", r.Session)
	}
	if in := r.Inbound; in != nil {
		for _, h := range []string{"anthropic-version", "anthropic-beta"} {
			if v := in.Header.Get(h); v != "" {
				req.Header.Set(h, v)
			}
		}
	}
	return req, nil
}

type noAuth struct{}

func (noAuth) Apply(context.Context, http.Header) error { return nil }
func (noAuth) Refresh(context.Context) error            { return nil }

var _ providers.Provider = (*Provider)(nil)

// State is the source's account state (resting after the lender refused).
func (p *Provider) State() *pool.State { return &p.acct.State }
