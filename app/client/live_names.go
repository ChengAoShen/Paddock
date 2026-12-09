package client

import (
	"context"
	"net/http"
	"net/url"
)

// The user renames an agent through agentd: PATCH /v1/sessions/{id}
// {name} (docs/archive/PLAN-旧版.md); a taken name gets "·2", an empty one is refused,
// and the team event "renamed" follows.

var _ Renamer = (*Live)(nil)

func (l *Live) Rename(ctx context.Context, id, name string) error {
	if err := l.agentd.do(ctx, http.MethodPatch, "/v1/sessions/"+url.PathEscape(id), map[string]string{"name": name}, nil); err != nil {
		return err
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}
