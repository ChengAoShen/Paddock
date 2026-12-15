package client

import (
	"context"
	"net/http"
	"net/url"
)

// A project's own settings (internal/team xteam.go): whether its agents
// and agents of other teams may message each other.

// ProjectSettings are a project's settings.
type ProjectSettings struct {
	// AllowOtherTeams: agents of other teams may message this project's
	// agents, and they may message them (default on).
	AllowOtherTeams bool `json:"allow_other_teams"`
}

// ProjectSettingsAPI is a source whose Hub keeps a project's settings.
type ProjectSettingsAPI interface {
	ProjectSettings(ctx context.Context, project string) (ProjectSettings, error)
	SetProjectSettings(ctx context.Context, project string, s ProjectSettings) (ProjectSettings, error)
}

var (
	_ ProjectSettingsAPI = (*Live)(nil)
)

func (a *Agentd) ProjectSettings(ctx context.Context, project string) (ProjectSettings, error) {
	var out ProjectSettings
	err := a.do(ctx, http.MethodGet, "/v1/projects/"+url.PathEscape(project)+"/settings", nil, &out)
	return out, err
}

func (a *Agentd) SetProjectSettings(ctx context.Context, project string, s ProjectSettings) (ProjectSettings, error) {
	var out ProjectSettings
	err := a.do(ctx, http.MethodPut, "/v1/projects/"+url.PathEscape(project)+"/settings", s, &out)
	return out, err
}

func (l *Live) ProjectSettings(ctx context.Context, project string) (ProjectSettings, error) {
	v, err := l.agentd.ProjectSettings(ctx, project)
	return v, oldHub(err)
}

func (l *Live) SetProjectSettings(ctx context.Context, project string, s ProjectSettings) (ProjectSettings, error) {
	v, err := l.agentd.SetProjectSettings(ctx, project, s)
	return v, oldHub(err)
}
