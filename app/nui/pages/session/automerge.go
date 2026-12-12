package session

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// autoMergeItem is a team lead's "Auto-merge" line in the ⋯: follow the
// Hub's setting, on, or off for this team (PUT /v1/teams/{id}/auto-merge).
// autoMergeItems are the team's auto-merge, three lines under its group
// label in the ⋯'s More (one level, no submenu): follow the Hub, on, off,
// the one in force checked.
func autoMergeItems(m *ui.Menu, p *nui.Page, d *client.SessionDetail) {
	if _, ok := p.App.Backend().Source().(client.TeamAPI); !ok {
		return
	}
	cur := d.Task.AutoMerge
	nui.MenuGroup(m, "automerge", nui.T("Auto-merge"), false)
	opt := func(name string, want *bool) {
		checked := (cur == nil) == (want == nil) && (cur == nil || *cur == *want)
		if nui.MenuLine(m.Item(name).Checked(checked), "", name, "").Chosen() && !checked {
			p.App.Do(func(ctx context.Context, s client.Source) error {
				am, ok := s.(client.TeamAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return am.SetTeamAutoMerge(ctx, d.Task.ID, want)
			}, nil)
		}
	}
	t, f := true, false
	opt(nui.T("Follow the Hub's setting"), nil)
	opt(nui.T("On"), &t)
	opt(nui.T("Off"), &f)
}
