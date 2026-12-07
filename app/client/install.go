package client

import (
	"context"
	"net/http"
	"net/url"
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

// Installer installs agent programs on the Hub.
type Installer interface {
	InstallAgent(ctx context.Context, agent string) (*AgentInstall, error)
	AgentInstallStatus(ctx context.Context, agent string) (*AgentInstall, error)
}

var _ Installer = (*Live)(nil)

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
