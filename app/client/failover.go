package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// FailoverSetter changes when the gateway switches accounts.
type FailoverSetter interface {
	SetFailover(ctx context.Context, mode string) error
}

var _ FailoverSetter = (*Live)(nil)

// TiersSetter makes a gateway group route by difficulty.
type TiersSetter interface {
	SetTiers(ctx context.Context, group string, tiers *Tiers) error
}

var _ TiersSetter = (*Live)(nil)

// SetTiers sets a group's difficulty tiers (made when missing); nil or
// empty tiers turn difficulty routing off for it.
func (l *Live) SetTiers(ctx context.Context, group string, tiers *Tiers) error {
	b, err := json.Marshal(map[string]any{"group": group, "tiers": tiers})
	if err != nil {
		return err
	}
	return l.putSettings(ctx, string(b))
}

// SetFailover sets the gateway's failover: "on", "quota" or "off".
func (l *Live) SetFailover(ctx context.Context, mode string) error {
	b, _ := json.Marshal(map[string]string{"failover": mode})
	return l.putSettings(ctx, string(b))
}

// AccountsRescanner has the gateway pick up accounts signed in to the
// homes Paddock manages; restart: a subscription new to the gateway
// needs Paddock restarted.
type AccountsRescanner interface {
	RescanAccounts(ctx context.Context) (added int, restart bool, err error)
}

// StrategySetter sets how a provider's accounts take turns.
type StrategySetter interface {
	SetStrategy(ctx context.Context, provider, strategy string) error
}

var (
	_ AccountsRescanner = (*Live)(nil)
	_ StrategySetter    = (*Live)(nil)
)

func (l *Live) RescanAccounts(ctx context.Context) (int, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(l.gateway.Base, "/")+"/paddock/accounts/rescan", nil)
	if err != nil {
		return 0, false, err
	}
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return 0, false, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return 0, false, &gatewayError{strings.TrimSpace("gateway: " + res.Status + " " + string(msg))}
	}
	var out struct {
		Added   int  `json:"added"`
		Restart bool `json:"restart"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return 0, false, err
	}
	l.notify(Change{Kind: "workspace"})
	return out.Added, out.Restart, nil
}

// SetStrategy sets provider's account order: smart (""), order, rotate,
// usage or pace.
func (l *Live) SetStrategy(ctx context.Context, provider, strategy string) error {
	b, _ := json.Marshal(map[string]string{"provider": provider, "strategy": strategy})
	return l.putSettings(ctx, string(b))
}

// putSettings sends one PUT /paddock/settings and refreshes the workspace.
func (l *Live) putSettings(ctx context.Context, body string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, strings.TrimRight(l.gateway.Base, "/")+"/paddock/settings",
		strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return &gatewayError{strings.TrimSpace("gateway: " + res.Status + " " + string(msg))}
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

// Preset is a vendor Paddock knows (`paddock presets`), to add with a key.
type Preset struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	NameZH  string       `json:"name_zh,omitempty"`
	Group   string       `json:"group"`
	Icon    string       `json:"icon"`
	KeysURL string       `json:"keys_url,omitempty"`
	NoKey   bool         `json:"no_key,omitempty"`
	Plans   []PresetPlan `json:"plans"`
}

// PresetPlan is one of a preset's plans or regions.
type PresetPlan struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // plan | payg | free | local
}

// ProviderAdder adds a coding plan or an API key to the gateway.
type ProviderAdder interface {
	Presets(ctx context.Context) ([]Preset, error)
	AddProvider(ctx context.Context, preset, plan, key string) (string, error)
}

var _ ProviderAdder = (*Live)(nil)

func (l *Live) Presets(ctx context.Context) ([]Preset, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(l.gateway.Base, "/")+"/paddock/presets", nil)
	if err != nil {
		return nil, err
	}
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, &gatewayError{"gateway: " + res.Status}
	}
	var out []Preset
	return out, json.NewDecoder(res.Body).Decode(&out)
}

func (l *Live) AddProvider(ctx context.Context, preset, plan, key string) (string, error) {
	b, _ := json.Marshal(map[string]string{"preset": preset, "plan": plan, "key": key})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(l.gateway.Base, "/")+"/paddock/providers", strings.NewReader(string(b)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if res.StatusCode != http.StatusOK {
		return "", &gatewayError{strings.TrimSpace(string(body))}
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(body, &out)
	l.notify(Change{Kind: "workspace"})
	return out.ID, nil
}

var _ ProviderAdder = (*Mock)(nil)

// Presets in the sample workspace: a few, as the gateway lists them.
func (m *Mock) Presets(ctx context.Context) ([]Preset, error) {
	return []Preset{
		{ID: "anthropic", Name: "Anthropic API", Icon: "claude", KeysURL: "https://console.anthropic.com/settings/keys",
			Plans: []PresetPlan{{ID: "api", Name: "Pay as you go", Kind: "payg"}}},
		{ID: "openai", Name: "OpenAI API", Icon: "openai", KeysURL: "https://platform.openai.com/api-keys",
			Plans: []PresetPlan{{ID: "api", Name: "Pay as you go", Kind: "payg"}}},
		{ID: "zhipu", Name: "Zhipu GLM", NameZH: "智谱 GLM", Icon: "zhipu", KeysURL: "https://open.bigmodel.cn/usercenter/apikeys",
			Plans: []PresetPlan{{ID: "coding", Name: "Coding Plan", Kind: "plan"}, {ID: "api", Name: "API", Kind: "payg"}}},
		{ID: "kimi", Name: "Kimi", Icon: "kimi", Plans: []PresetPlan{{ID: "coding", Name: "Kimi Code", Kind: "plan"}}},
		{ID: "deepseek", Name: "DeepSeek", Icon: "deepseek", Plans: []PresetPlan{{ID: "api", Name: "API", Kind: "payg"}}},
	}, nil
}

func (m *Mock) AddProvider(ctx context.Context, preset, plan, key string) (string, error) {
	return preset, nil
}

// AccountEditor changes the pool's accounts: an API key's key, removing
// one Paddock added, signing out of one Paddock signed in to.
type AccountEditor interface {
	SetProviderKey(ctx context.Context, provider, key string) error
	RemoveProvider(ctx context.Context, provider string) error
	RemoveAccount(ctx context.Context, provider, account string) error
}

var _ AccountEditor = (*Live)(nil)

func (l *Live) gw(ctx context.Context, method, path string, body any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(l.gateway.Base, "/")+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return &gatewayError{strings.TrimSpace(string(msg))}
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

func (l *Live) SetProviderKey(ctx context.Context, provider, key string) error {
	return l.gw(ctx, http.MethodPut, "/paddock/providers/"+url.PathEscape(provider), map[string]string{"key": key})
}

func (l *Live) RemoveProvider(ctx context.Context, provider string) error {
	return l.gw(ctx, http.MethodDelete, "/paddock/providers/"+url.PathEscape(provider), nil)
}

func (l *Live) RemoveAccount(ctx context.Context, provider, account string) error {
	return l.gw(ctx, http.MethodDelete, "/paddock/accounts/"+url.PathEscape(provider)+"/"+url.PathEscape(account), nil)
}

var _ AccountEditor = (*Mock)(nil)

func (m *Mock) SetProviderKey(ctx context.Context, provider, key string) error { return nil }
func (m *Mock) RemoveProvider(ctx context.Context, provider string) error {
	m.mu.Lock()
	m.st.ws.Accounts = slices.DeleteFunc(m.st.ws.Accounts, func(a Account) bool { return a.Provider == provider })
	m.mu.Unlock()
	m.notify(Change{Kind: "workspace"})
	return nil
}
func (m *Mock) RemoveAccount(ctx context.Context, provider, account string) error {
	m.mu.Lock()
	m.st.ws.Accounts = slices.DeleteFunc(m.st.ws.Accounts, func(a Account) bool { return a.ID == provider+"/"+account })
	m.mu.Unlock()
	m.notify(Change{Kind: "workspace"})
	return nil
}
