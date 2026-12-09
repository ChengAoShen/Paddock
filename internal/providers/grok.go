package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
)

// The X / Grok subscription (SuperGrok, X Premium+) through xAI's Grok
// Build CLI sign-in: OpenAI's Responses API at cli-chat-proxy.grok.com
// with the CLI's bearer key. Where the sign-in lives and the request
// quirks follow magpie's provider/grok.go (MIT); magpie moved the rest
// (renewal, usage) into a plugin whose source isn't public, so renewal
// here is the CLI's own (`grok models` renews its token) and usage is not
// read.

// GrokBase is Grok Build's API.
var GrokBase = "https://cli-chat-proxy.grok.com/v1"

// GrokHome is $GROK_HOME, else ~/.grok.
func GrokHome() string {
	if h := os.Getenv("GROK_HOME"); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".grok")
}

// GrokProvider pools Grok Build sign-ins, one per GROK_HOME.
type GrokProvider struct {
	id     string
	accts  []*Account
	client *http.Client
	fixed  []string

	mu       sync.Mutex
	models   []string
	modelsAt time.Time
}

// NewGrokProvider reads the sign-ins in c.Homes (default GrokHome()).
func NewGrokProvider(c config.Provider) (*GrokProvider, error) {
	client, err := ClientFor(c.Proxy)
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", c.ID, err)
	}
	homes := c.Homes
	if len(homes) == 0 {
		homes = []string{GrokHome()}
	}
	p := &GrokProvider{id: c.ID, client: client, fixed: c.Models}
	seen := map[string]bool{}
	for _, h := range homes {
		h = expandHome(h)
		a := &grokAuth{home: h}
		if err := a.load(); err != nil {
			continue
		}
		// Who it is, the account's email, makes the id; one of no known
		// email, its home (as every id was made before 0.0.7).
		old := shortHash("grok:" + h)
		id := old
		if a.email != "" {
			id = AccountID("grok", strings.ToLower(a.email))
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		label := a.email
		if label == "" {
			label = filepath.Base(h)
		}
		p.accts = append(p.accts, newAccount(id, label, a, old))
	}
	if len(p.accts) == 0 {
		return nil, fmt.Errorf("provider %s: no Grok Build sign-in found in %v", c.ID, homes)
	}
	return p, nil
}

func (p *GrokProvider) ID() string                       { return p.id }
func (p *GrokProvider) Kind() string                     { return "grok" }
func (p *GrokProvider) Accounts() []*Account             { return p.accts }
func (p *GrokProvider) Formats(string) []Format          { return []Format{Responses} }
func (p *GrokProvider) Client() *http.Client             { return p.client }
func (p *GrokProvider) Observe(*Account, *http.Response) {}

// Models lists the account's models (GET /models), else grok-4.7.
func (p *GrokProvider) Models(ctx context.Context) []string {
	if len(p.fixed) > 0 {
		return p.fixed
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.models != nil && time.Since(p.modelsAt) < time.Hour {
		return p.models
	}
	p.modelsAt = time.Now()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, GrokBase+"/models", nil)
	if err == nil && p.accts[0].Auth.Apply(ctx, req.Header) == nil {
		if resp, err := p.client.Do(req); err == nil {
			var out struct {
				Data []struct {
					ID string `json:"id"`
				} `json:"data"`
			}
			if resp.StatusCode == 200 && json.NewDecoder(resp.Body).Decode(&out) == nil {
				var ids []string
				for _, d := range out.Data {
					ids = append(ids, d.ID)
				}
				sort.Strings(ids)
				p.models = ids
			}
			resp.Body.Close()
		}
	}
	if len(p.models) == 0 {
		p.models = []string{"grok-4.7"}
	}
	return p.models
}

func (p *GrokProvider) Build(ctx context.Context, a *Account, r Request) (*http.Request, error) {
	body, err := grokShaped(r.Body, r.Model)
	if err != nil {
		return nil, err
	}
	req, err := newReq(ctx, GrokBase+"/responses", body)
	if err != nil {
		return nil, err
	}
	if err := a.Auth.Apply(ctx, req.Header); err != nil {
		return nil, err
	}
	if r.Session != "" {
		req.Header.Set("x-grok-conv-id", r.Session)
	}
	return req, nil
}

// grokTools are the tool types Grok's Responses API takes; one of any
// other type has the whole request refused.
var grokTools = map[string]bool{"function": true, "web_search": true, "x_search": true, "image_generation": true,
	"collections_search": true, "file_search": true, "code_execution": true, "code_interpreter": true, "mcp": true,
	"shell": true, "tool_search": true}

// grokShaped fits a Responses body to Grok (magpie's grokShaped).
func grokShaped(in []byte, model string) ([]byte, error) {
	var b map[string]any
	if err := json.Unmarshal(in, &b); err != nil {
		return nil, err
	}
	b["model"] = model
	b["stream"] = true
	if tools, ok := b["tools"].([]any); ok {
		var kept []any
		for _, t := range tools {
			tm, _ := t.(map[string]any)
			typ, _ := tm["type"].(string)
			if !grokTools[typ] {
				continue
			}
			delete(tm, "external_web_access")
			kept = append(kept, tm)
		}
		if len(kept) == 0 {
			delete(b, "tools")
		} else {
			b["tools"] = kept
		}
	}
	if _, ok := b["tools"]; !ok {
		delete(b, "tool_choice")
	}
	if items, ok := b["input"].([]any); ok {
		for _, it := range items {
			im, _ := it.(map[string]any)
			if c, has := im["content"]; has && c == nil && im["type"] == "reasoning" {
				delete(im, "content")
			}
		}
	}
	return json.Marshal(b)
}

type grokAuth struct {
	home string

	mu      sync.Mutex
	key     string
	email   string
	expires time.Time
}

func (a *grokAuth) load() error {
	b, err := os.ReadFile(filepath.Join(a.home, "auth.json"))
	if err != nil {
		return err
	}
	var m map[string]struct {
		Key       string `json:"key"`
		Email     string `json:"email"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	issuers := make([]string, 0, len(m))
	for k := range m {
		issuers = append(issuers, k)
	}
	sort.Strings(issuers)
	for _, k := range issuers {
		if c := m[k]; c.Key != "" {
			a.mu.Lock()
			a.key, a.email = c.Key, c.Email
			a.expires, _ = time.Parse(time.RFC3339, c.ExpiresAt)
			a.mu.Unlock()
			return nil
		}
	}
	return errors.New("no Grok sign-in")
}

func (a *grokAuth) Apply(ctx context.Context, h http.Header) error {
	a.mu.Lock()
	stale := !a.expires.IsZero() && time.Until(a.expires) < time.Minute
	a.mu.Unlock()
	if stale {
		_ = a.Refresh(ctx)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	h.Set("Authorization", "Bearer "+a.key)
	return nil
}

// Refresh has the Grok CLI renew its token (it does as it lists models),
// then reads it again.
func (a *grokAuth) Refresh(ctx context.Context) error {
	bin := ""
	for _, c := range []string{filepath.Join(a.home, "bin", "grok"), "grok"} {
		if p, err := exec.LookPath(c); err == nil {
			bin = p
			break
		}
	}
	if bin == "" {
		return a.load()
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "models")
	cmd.Env = append(os.Environ(), "GROK_HOME="+a.home)
	_ = cmd.Run()
	if err := a.load(); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.expires.IsZero() && a.expires.Before(time.Now()) {
		return errors.New("Grok sign-in expired: run grok login")
	}
	if strings.TrimSpace(a.key) == "" {
		return errors.New("no Grok sign-in")
	}
	return nil
}
