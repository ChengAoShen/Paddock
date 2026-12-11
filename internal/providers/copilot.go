package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
	"paddock/internal/modelinfo"
	"paddock/internal/pool"
)

// GitHub Copilot, reached the way the VS Code extension reaches it.
const (
	copilotTokenURL    = "https://api.github.com/copilot_internal/v2/token"
	copilotDefaultAPI  = "https://api.githubcopilot.com"
	copilotEditor      = "vscode/1.140.0"
	copilotPlugin      = "copilot-chat/0.68.0"
	copilotUA          = "GitHubCopilotChat/0.68.0"
	copilotIntegration = "vscode-chat"
	copilotAPIVersion  = "2026-01-09"
	copilotModelsAPI   = "2026-08-01"
)

func copilotEditorHeaders(h http.Header) {
	h.Set("Editor-Version", copilotEditor)
	h.Set("Editor-Plugin-Version", copilotPlugin)
	h.Set("Copilot-Integration-Id", copilotIntegration)
	h.Set("User-Agent", copilotUA)
}

// CopilotProvider pools the GitHub accounts Paddock signed in to Copilot
// (homes under <paddockHome>/accounts/copilot) and the one signed in to
// Copilot in an editor (apps.json, hosts.json): that is this machine's
// own login, out of the pool unless put in (SetOwnPooled).
type CopilotProvider struct {
	id     string
	client *http.Client

	amu    sync.RWMutex // accts, seen, homes, editor, own: AddHomes adds to them
	accts  []*Account
	seen   map[string]bool   // tokens and users in the pool
	homes  map[string]string // account id -> its managed home
	editor map[string]bool   // accounts of the editor's sign-in only
	own    roster            // the editor's sign-in as an own login (only its own-home part is used)

	mu       sync.Mutex
	models   map[string][]Format
	infos    map[string]modelinfo.Info
	order    []string
	listedAt time.Time
}

// ModelInfo is what Copilot's model listing says of model: the prompt it
// takes (max_prompt_tokens, else the window), its reply limit, efforts and
// whether it sees images.
func (p *CopilotProvider) ModelInfo(model string) (modelinfo.Info, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	in, ok := p.infos[model]
	return in, ok
}

// NewCopilotProvider reads the editor sign-ins (apps.json, hosts.json), or
// the GitHub tokens given as keys, and the sign-ins in c.Homes.
func NewCopilotProvider(c config.Provider) (*CopilotProvider, error) {
	client, err := ClientFor(c.Proxy)
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", c.ID, err)
	}
	p := &CopilotProvider{id: c.ID, client: client, seen: map[string]bool{}, homes: map[string]string{}, editor: map[string]bool{},
		own: newRoster("copilot", "", nil, nil)}
	// Paddock's sign-ins first: one of the same person as the editor's is
	// that person's account.
	p.AddHomes(c.Homes)
	p.amu.Lock()
	if len(c.Keys) > 0 {
		for _, k := range c.Keys {
			p.addLocked(k, "", "")
		}
	} else {
		p.addEditorLocked(CopilotTokens(CopilotDir()))
	}
	p.amu.Unlock()
	if len(p.accts) == 0 {
		return nil, fmt.Errorf("provider %s: no Copilot sign-in found", c.ID)
	}
	return p, nil
}

// addLocked adds a GitHub token, unless it or its user is in the pool.
func (p *CopilotProvider) addLocked(tok, user, home string) bool {
	u := "user:" + strings.ToLower(user)
	if p.seen[tok] || user != "" && p.seen[u] {
		return false
	}
	p.seen[tok] = true
	if user != "" {
		p.seen[u] = true
	}
	label := user
	if label == "" {
		label = keyTail(tok)
	}
	// Who it is, the GitHub login, makes the id; a token of no known
	// login, the token (as every id was made before 0.0.7).
	id := shortHash(tok)
	if user != "" {
		id = AccountID("copilot", strings.ToLower(user))
	}
	p.accts = append(slices.Clip(p.accts), newAccount(id, label, &copilotAuth{gh: tok, client: p.client}, shortHash(tok)))
	if home != "" {
		p.homes[id] = home
	}
	return true
}

// addEditorLocked adds the editor's sign-in (token -> user) as the own
// login, and notes who it is.
func (p *CopilotProvider) addEditorLocked(tokens map[string]string) {
	users := make([]string, 0, len(tokens))
	for tok, user := range tokens {
		users = append(users, user)
		if p.addLocked(tok, user, "") {
			p.editor[p.accts[len(p.accts)-1].ID] = true
		}
	}
	if len(tokens) == 0 {
		return
	}
	slices.Sort(users)
	p.own.add([]string{""})
	if u := users[0]; u != "" {
		p.own.at[""] = person{key: strings.ToLower(u), label: u}
	} else {
		p.own.at[""] = person{key: "\x00editor", label: "GitHub"}
	}
	p.own.noteOwn()
}

func (p *CopilotProvider) OwnHome() (OwnHome, bool) {
	p.amu.RLock()
	defer p.amu.RUnlock()
	return p.own.ownHome()
}

func (p *CopilotProvider) SetOwnPooled(on bool) {
	p.amu.Lock()
	defer p.amu.Unlock()
	p.own.ownOut = !on
}

func (p *CopilotProvider) RestoreOwn(saved OwnHome) {
	p.amu.Lock()
	defer p.amu.Unlock()
	p.own.restoreOwn(saved)
}

// AddHomes adds the GitHub sign-ins kept in homes (folders holding an
// apps.json as Copilot's editors write it) not in the pool yet.
func (p *CopilotProvider) AddHomes(homes []string) int {
	p.amu.Lock()
	defer p.amu.Unlock()
	n := 0
	for _, h := range homes {
		for tok, user := range CopilotTokens(h) {
			if p.addLocked(tok, user, h) {
				n++
			} else if id := AccountID("copilot", strings.ToLower(user)); user != "" && p.editor[id] {
				// The editor's person signed in through Paddock too: in
				// the pool whether or not the own login is.
				delete(p.editor, id)
				p.homes[id] = h
				n++
			}
		}
	}
	return n
}

func (p *CopilotProvider) AccountHome(id string) string {
	p.amu.RLock()
	defer p.amu.RUnlock()
	return p.homes[id]
}

func (p *CopilotProvider) RemoveAccount(id string) (string, bool) {
	p.amu.Lock()
	defer p.amu.Unlock()
	for _, a := range p.accts {
		if a.ID != id {
			continue
		}
		if ca, ok := a.Auth.(*copilotAuth); ok {
			delete(p.seen, ca.gh)
		}
		delete(p.seen, "user:"+strings.ToLower(a.Label))
		home := p.homes[id]
		delete(p.homes, id)
		p.accts = slices.DeleteFunc(slices.Clone(p.accts), func(x *Account) bool { return x.ID == id })
		return home, true
	}
	return "", false
}

// CopilotTokens reads the GitHub sign-ins in dir's apps.json or
// hosts.json (Copilot's editors' format): token -> user.
func CopilotTokens(dir string) map[string]string {
	out := map[string]string{}
	if dir == "" {
		return out
	}
	for _, f := range []string{"apps.json", "hosts.json"} {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			continue
		}
		var m map[string]struct {
			User       string `json:"user"`
			OAuthToken string `json:"oauth_token"`
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		for host, v := range m {
			if strings.HasPrefix(host, "github.com") && v.OAuthToken != "" {
				out[v.OAuthToken] = v.User
			}
		}
		if len(out) > 0 {
			break
		}
	}
	return out
}

func (p *CopilotProvider) ID() string   { return p.id }
func (p *CopilotProvider) Kind() string { return "copilot" }
func (p *CopilotProvider) Billing() pool.BillingInfo {
	return pool.BillingInfo{Kind: pool.BillingPlan, Preset: "copilot"}
}
func (p *CopilotProvider) Accounts() []*Account {
	p.amu.RLock()
	defer p.amu.RUnlock()
	if !p.own.ownOut {
		return slices.Clone(p.accts)
	}
	out := make([]*Account, 0, len(p.accts))
	for _, a := range p.accts {
		if !p.editor[a.ID] {
			out = append(out, a)
		}
	}
	return out
}
func (p *CopilotProvider) Client() *http.Client { return p.client }

func (p *CopilotProvider) Models(ctx context.Context) []string {
	p.list(ctx)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.order
}

// Formats prefers Anthropic Messages, then Responses, then Chat, as the
// model's supported endpoints allow.
func (p *CopilotProvider) Formats(model string) []Format {
	p.mu.Lock()
	defer p.mu.Unlock()
	if f, ok := p.models[model]; ok && len(f) > 0 {
		return f
	}
	return []Format{Chat}
}

func (p *CopilotProvider) list(ctx context.Context) {
	p.mu.Lock()
	if time.Since(p.listedAt) < 10*time.Minute {
		p.mu.Unlock()
		return
	}
	accts := p.Accounts()
	if len(accts) > 0 { // none in the pool: listed once one is
		p.listedAt = time.Now()
	}
	p.mu.Unlock()
	if len(accts) == 0 {
		return
	}
	a := accts[0].Auth.(*copilotAuth)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	base, err := a.base(ctx)
	if err != nil {
		return
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err := a.Apply(ctx, req.Header); err != nil {
		return
	}
	copilotEditorHeaders(req.Header)
	req.Header.Set("X-GitHub-Api-Version", copilotModelsAPI)
	resp, err := p.client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var list struct {
		Data []struct {
			ID                 string   `json:"id"`
			ModelPickerEnabled bool     `json:"model_picker_enabled"`
			SupportedEndpoints []string `json:"supported_endpoints"`
			Capabilities       struct {
				Type   string `json:"type"`
				Limits struct {
					Window int `json:"max_context_window_tokens"`
					Prompt int `json:"max_prompt_tokens"`
					Output int `json:"max_output_tokens"`
				} `json:"limits"`
				Supports struct {
					Vision  bool     `json:"vision"`
					Efforts []string `json:"reasoning_effort"`
				} `json:"supports"`
			} `json:"capabilities"`
		} `json:"data"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&list) != nil {
		return
	}
	models := map[string][]Format{}
	infos := map[string]modelinfo.Info{}
	var order []string
	for _, m := range list.Data {
		if m.Capabilities.Type != "" && m.Capabilities.Type != "chat" {
			continue
		}
		lim, sup := m.Capabilities.Limits, m.Capabilities.Supports
		window := lim.Prompt // what Copilot refuses a longer prompt by
		if window <= 0 {
			window = lim.Window
		}
		infos[m.ID] = modelinfo.Info{Window: window, MaxOutput: lim.Output, Efforts: sup.Efforts, Images: sup.Vision}
		var fs []Format
		eps := strings.Join(m.SupportedEndpoints, " ")
		if strings.Contains(eps, "/v1/messages") {
			fs = append(fs, Anthropic)
		}
		if strings.Contains(eps, "/responses") {
			fs = append(fs, Responses)
		}
		if strings.Contains(eps, "/chat/completions") || len(m.SupportedEndpoints) == 0 {
			fs = append(fs, Chat)
		}
		if _, dup := models[m.ID]; !dup {
			order = append(order, m.ID)
		}
		models[m.ID] = fs
	}
	p.mu.Lock()
	p.models, p.infos, p.order = models, infos, order
	p.mu.Unlock()
}

func (p *CopilotProvider) Build(ctx context.Context, a *Account, r Request) (*http.Request, error) {
	auth := a.Auth.(*copilotAuth)
	base, err := auth.base(ctx)
	if err != nil {
		return nil, err
	}
	path := "/chat/completions"
	switch r.Format {
	case Anthropic:
		path = "/v1/messages"
	case Responses:
		path = "/responses"
	}
	req, err := newReq(ctx, base+path, r.Body)
	if err != nil {
		return nil, err
	}
	if err := auth.Apply(ctx, req.Header); err != nil {
		return nil, err
	}
	h := req.Header
	copilotEditorHeaders(h)
	h.Set("X-GitHub-Api-Version", copilotAPIVersion)
	h.Set("Openai-Intent", "conversation-panel")
	if r.UserTurn {
		h.Set("X-Initiator", "user")
	} else {
		h.Set("X-Initiator", "agent")
	}
	if r.Images {
		h.Set("Copilot-Vision-Request", "true")
	}
	if r.Format == Anthropic {
		h.Set("anthropic-version", "2023-06-01")
	}
	return req, nil
}

func (p *CopilotProvider) Observe(*Account, *http.Response) {}

// copilotAuth exchanges a GitHub token for a short-lived Copilot token.
type copilotAuth struct {
	gh      string
	client  *http.Client
	mu      sync.Mutex
	token   string
	expires time.Time
	api     string
	refused time.Time
}

func (c *copilotAuth) exchange(ctx context.Context) error {
	if time.Since(c.refused) < 5*time.Minute {
		return fmt.Errorf("Copilot refused this GitHub token recently")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, copilotTokenURL, nil)
	req.Header.Set("Authorization", "token "+c.gh)
	req.Header.Set("Accept", "application/json")
	copilotEditorHeaders(req.Header)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		c.refused = time.Now()
		return fmt.Errorf("Copilot token exchange refused (%d)", resp.StatusCode)
	}
	var out struct {
		Token     string `json:"token"`
		ExpiresAt int64  `json:"expires_at"`
		Endpoints struct {
			API string `json:"api"`
		} `json:"endpoints"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Token == "" {
		return fmt.Errorf("Copilot token exchange failed (%d)", resp.StatusCode)
	}
	c.token, c.expires, c.api = out.Token, time.Unix(out.ExpiresAt, 0), strings.TrimRight(out.Endpoints.API, "/")
	return nil
}

func (c *copilotAuth) ensure(ctx context.Context) error {
	if c.token != "" && time.Until(c.expires) > 2*time.Minute {
		return nil
	}
	return c.exchange(ctx)
}

func (c *copilotAuth) base(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensure(ctx); err != nil {
		return "", err
	}
	if c.api != "" {
		return c.api, nil
	}
	return copilotDefaultAPI, nil
}

func (c *copilotAuth) Apply(ctx context.Context, h http.Header) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensure(ctx); err != nil {
		return err
	}
	h.Set("Authorization", "Bearer "+c.token)
	return nil
}

func (c *copilotAuth) Refresh(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.token = ""
	return c.exchange(ctx)
}
