package client

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AgentInstall is a one-click install of an agent program (agentd's
// InstallJob).
type AgentInstall struct {
	Agent   string    `json:"agent"`
	Via     string    `json:"via"` // npm | brew | winget | script …
	Cmd     string    `json:"cmd"`
	Running bool      `json:"running"`
	OK      bool      `json:"ok"`
	Error   string    `json:"error,omitempty"`
	Log     string    `json:"log"`
	Started time.Time `json:"started"`
}

func (l *Live) InstallAgent(ctx context.Context, agent string) (*AgentInstall, error) {
	var j AgentInstall
	err := l.agentd.do(ctx, http.MethodPost, "/v1/agents/"+url.PathEscape(agent)+"/install", map[string]any{}, &j)
	return &j, err
}

func (l *Live) AgentInstallStatus(ctx context.Context, agent string) (*AgentInstall, error) {
	var j AgentInstall
	err := l.agentd.do(ctx, http.MethodGet, "/v1/agents/"+url.PathEscape(agent)+"/install", nil, &j)
	if err == nil && !j.Running && j.OK {
		l.notify(Change{Kind: "workspace"}) // the program shows installed
	}
	return &j, err
}

// DeviceNode is the Hub's name of the node behind a Device.ID: empty for
// the Hub itself.
func DeviceNode(device string) string {
	switch n := strings.TrimPrefix(device, "node:"); n {
	case "", "local", "this", "hub":
		return ""
	default:
		return n
	}
}

func (l *Live) InstallAgentOn(ctx context.Context, device, agent string) (*AgentInstall, error) {
	node := DeviceNode(device)
	if node == "" {
		return l.InstallAgent(ctx, agent)
	}
	var j AgentInstall
	err := l.agentd.doNew(ctx, http.MethodPost, "/v1/nodes/"+url.PathEscape(node)+"/agents/"+url.PathEscape(agent)+"/install", map[string]any{}, &j)
	return &j, err
}

func (l *Live) AgentInstallStatusOn(ctx context.Context, device, agent string) (*AgentInstall, error) {
	node := DeviceNode(device)
	if node == "" {
		return l.AgentInstallStatus(ctx, agent)
	}
	var j AgentInstall
	err := l.agentd.doNew(ctx, http.MethodGet, "/v1/nodes/"+url.PathEscape(node)+"/agents/"+url.PathEscape(agent)+"/install", nil, &j)
	if err == nil && !j.Running && j.OK {
		l.notify(Change{Kind: "workspace"}) // the node reports it installed
	}
	return &j, err
}

// AgentSetup is how an agent program is set up (agentd's AgentSetup):
// through the pool or direct to its own subscription.
type AgentSetup struct {
	Agent    string   `json:"agent"`
	Mode     string   `json:"mode"` // pool | direct
	Model    string   `json:"model,omitempty"`
	Wireable bool     `json:"wireable"` // Paddock can point its own config at the gateway
	Wired    bool     `json:"wired"`    // it has
	Gateway  bool     `json:"gateway"`  // its own config points at the gateway now
	Note     string   `json:"note,omitempty"`
	Changes  []string `json:"changes,omitempty"` // files the last setup changed
	// Switch: direct, but moving to its next signed-in account when one
	// runs out; Switchable: the agent can (Claude Code, Codex).
	Switch     bool `json:"switch,omitempty"`
	Switchable bool `json:"switchable,omitempty"`
}

func (l *Live) SetUpDirect(ctx context.Context, agent string, switchAccounts bool) (*AgentSetup, error) {
	var s AgentSetup
	err := l.agentd.do(ctx, http.MethodPost, "/v1/agents/"+url.PathEscape(agent)+"/setup", map[string]any{"mode": "direct", "switch": switchAccounts}, &s)
	l.notify(Change{Kind: "workspace"})
	return &s, err
}

func (l *Live) AgentSetup(ctx context.Context, agent string) (*AgentSetup, error) {
	var s AgentSetup
	err := l.agentd.do(ctx, http.MethodGet, "/v1/agents/"+url.PathEscape(agent)+"/setup", nil, &s)
	return &s, err
}

func (l *Live) SetUpAgent(ctx context.Context, agent, mode, model string) (*AgentSetup, error) {
	var s AgentSetup
	err := l.agentd.do(ctx, http.MethodPost, "/v1/agents/"+url.PathEscape(agent)+"/setup", map[string]string{"mode": mode, "model": model}, &s)
	l.notify(Change{Kind: "workspace"})
	return &s, err
}
