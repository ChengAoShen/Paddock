package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// Auto-merge of a member's branch into its lead's, and the daily removal
// of merged worktrees (internal/team automerge.go, housekeep.go): the
// Hub's two switches (GET/PUT /v1/reclaim) and a team's own for the first.

// HubSwitches are the Hub-wide switches; both are on until changed.
type HubSwitches struct {
	AutoMerge bool `json:"auto_merge"`
	AutoClean bool `json:"auto_clean"`
}

// AutoMerger is a source whose Hub merges and cleans on its own.
type AutoMerger interface {
	HubSwitches(ctx context.Context) (HubSwitches, error)
	// SetHubSwitches changes the ones given (nil: unchanged).
	SetHubSwitches(ctx context.Context, merge, clean *bool) error
	// SetTeamAutoMerge is a team's own auto-merge: true, false, or nil to
	// follow the Hub's.
	SetTeamAutoMerge(ctx context.Context, team string, on *bool) error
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

func (m *Mock) HubSwitches(ctx context.Context) (HubSwitches, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return HubSwitches{AutoMerge: m.autoMerge == nil || *m.autoMerge, AutoClean: m.autoClean == nil || *m.autoClean}, nil
}

func (m *Mock) SetHubSwitches(ctx context.Context, merge, clean *bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if merge != nil {
		v := *merge
		m.autoMerge = &v
	}
	if clean != nil {
		v := *clean
		m.autoClean = &v
	}
	return nil
}

func (m *Mock) SetTeamAutoMerge(ctx context.Context, team string, on *bool) error {
	m.mu.Lock()
	found, lead := false, ""
	set := func(t *Task) {
		if t.ID != team {
			return
		}
		found, lead = true, t.Lead
		t.AutoMerge = nil
		if on != nil {
			v := *on
			t.AutoMerge = &v
		}
	}
	for i := range m.st.ws.Tasks {
		set(&m.st.ws.Tasks[i])
	}
	for _, d := range m.st.sessions { // each conversation holds its own copy of the task
		set(&d.Task)
	}
	m.mu.Unlock()
	if !found {
		return fmt.Errorf("no such team: %s", team)
	}
	m.notify(Change{Kind: "workspace"})
	m.notify(Change{Kind: "session", SessionID: lead})
	return nil
}
