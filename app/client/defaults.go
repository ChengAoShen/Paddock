package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// AgentDefault is an agent program's defaults (internal/agentcfg
// Default): what a new session of it starts with unless the task says
// otherwise.
type AgentDefault struct {
	Model  string `json:"model,omitempty"`  // model id, provider/model or group/NAME
	Mode   string `json:"mode,omitempty"`   // permission or session mode
	Effort string `json:"effort,omitempty"` // reasoning effort
	// Direct sends Claude Code straight to Anthropic instead of through
	// the gateway (every agent goes through the gateway by default).
	Direct bool   `json:"direct,omitempty"`
	Device string `json:"device,omitempty"` // node; empty is the Hub
	// Driver: "native" talks to the agent in its own protocol through
	// Paddock's built-in driver; "" uses the ACP adapter.
	Driver string `json:"driver,omitempty"`
}

// ModelInfo is a model agents can ask for: the gateway's models and its
// groups.
type ModelInfo struct {
	ID    string `json:"id"`
	Icon  string `json:"icon,omitempty"`
	Group bool   `json:"group,omitempty"`
}

// DefaultsOps are sources that can change agents' defaults.
type DefaultsOps interface {
	SetDefault(ctx context.Context, agent string, d AgentDefault) error
}

func (a *Agentd) Defaults(ctx context.Context) (map[string]AgentDefault, error) {
	out := map[string]AgentDefault{}
	return out, a.do(ctx, http.MethodGet, "/v1/defaults", nil, &out)
}

func (a *Agentd) SetDefault(ctx context.Context, agent string, d AgentDefault) error {
	return a.do(ctx, http.MethodPut, "/v1/defaults/"+url.PathEscape(agent), d, nil)
}

// Models lists the gateway's models (GET /v1/models, OpenAI's shape).
func (g *Gateway) Models(ctx context.Context) ([]string, error) {
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := getJSON(ctx, g.HTTP, strings.TrimRight(g.Base, "/")+"/v1/models", &out); err != nil {
		return nil, err
	}
	var ids []string
	for _, m := range out.Data {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

// modelList merges model ids and group names into the picker's list.
func modelList(ids []string, groups []Group) []ModelInfo {
	seen := map[string]bool{}
	var out []ModelInfo
	for _, g := range groups {
		id := "group/" + g.ID
		if !seen[id] {
			seen[id] = true
			out = append(out, ModelInfo{ID: id, Group: true})
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, ModelInfo{ID: id, Icon: IconFor(id), Group: strings.HasPrefix(id, "group/")})
	}
	return out
}

func (l *Live) SetDefault(ctx context.Context, agent string, d AgentDefault) error {
	err := l.agentd.SetDefault(ctx, agent, d)
	if err == nil {
		l.notify(Change{Kind: "workspace"})
	}
	return err
}

func (m *Mock) SetDefault(ctx context.Context, agent string, d AgentDefault) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.ws.Defaults == nil {
		m.st.ws.Defaults = map[string]AgentDefault{}
	}
	m.st.ws.Defaults[agent] = d
	for i := range m.st.ws.Programs {
		p := &m.st.ws.Programs[i]
		if p.ID == agent {
			p.Model = d.Model
			p.Wiring = "gateway"
			if d.Direct {
				p.Wiring = "direct"
			}
		}
	}
	m.notify(Change{Kind: "workspace"})
	return nil
}

var (
	_ DefaultsOps = (*Live)(nil)
	_ DefaultsOps = (*Mock)(nil)
)

func getJSON(ctx context.Context, c *http.Client, u string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	res, err := httpClient(c).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", u, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
