package client

import (
	"context"
	"net/http"
	"net/url"
)

// Auto-merge of a member's branch into its lead's, and the daily removal
// of merged worktrees (internal/team automerge.go, internal/checkout housekeep.go): the
// Hub's two switches (GET/PUT /v1/reclaim) and a team's own for the first.

// HubSwitches are the Hub-wide switches; both are on until changed.
type HubSwitches struct {
	AutoMerge bool `json:"auto_merge"`
	AutoClean bool `json:"auto_clean"`
}

func (a *Agentd) HubSwitches(ctx context.Context) (HubSwitches, error) {
	var out struct {
		AutoMerge *bool `json:"auto_merge"`
		AutoClean *bool `json:"auto_clean"`
	}
	if err := a.do(ctx, http.MethodGet, "/v1/reclaim", nil, &out); err != nil {
		return HubSwitches{}, err
	}
	return HubSwitches{AutoMerge: out.AutoMerge == nil || *out.AutoMerge, AutoClean: out.AutoClean == nil || *out.AutoClean}, nil
}

func (a *Agentd) SetHubSwitches(ctx context.Context, merge, clean *bool) error {
	body := map[string]bool{}
	if merge != nil {
		body["auto_merge"] = *merge
	}
	if clean != nil {
		body["auto_clean"] = *clean
	}
	return a.do(ctx, http.MethodPut, "/v1/reclaim", body, nil)
}

func (a *Agentd) SetTeamAutoMerge(ctx context.Context, team string, on *bool) error {
	return a.do(ctx, http.MethodPut, "/v1/teams/"+url.PathEscape(team)+"/auto-merge", map[string]*bool{"on": on}, nil)
}

func (l *Live) HubSwitches(ctx context.Context) (HubSwitches, error) {
	s, err := l.agentd.HubSwitches(ctx)
	return s, oldHub(err)
}

func (l *Live) SetHubSwitches(ctx context.Context, merge, clean *bool) error {
	return oldHub(l.agentd.SetHubSwitches(ctx, merge, clean))
}

func (l *Live) SetTeamAutoMerge(ctx context.Context, team string, on *bool) error {
	err := oldHub(l.agentd.SetTeamAutoMerge(ctx, team, on))
	if err == nil {
		l.notify(Change{Kind: "workspace"})
		// The lead's open conversation carries the task's setting.
		if w, werr := l.Workspace(ctx); werr == nil {
			for _, t := range w.Tasks {
				if t.ID == team && t.Lead != "" {
					l.notify(Change{Kind: "session", SessionID: t.Lead})
				}
			}
		}
	}
	return err
}
