package session

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// autoMergeItem is a team lead's "Merge into lead" in the ⋯'s More: the
// team's auto-merge, one line with a submenu (follow the Hub's setting,
// on, off; the one in force checked), PUT /v1/teams/{id}/auto-merge.
func autoMergeItem(m *ui.Menu, p *nui.Page, d *client.SessionDetail, label string) {
	if _, ok := p.App.Backend().Source().(client.TeamAPI); !ok {
		return
	}
	cur := d.Task.AutoMerge
	nui.MenuLine(m.Submenu(label, func(m *ui.Menu) {
		opt := func(name string, want *bool) {
			checked := (cur == nil) == (want == nil) && (cur == nil || *cur == *want)
			if m.Item(name).Checked(checked).Chosen() && !checked {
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
		opt(nui.T("Merge automatically: follow the Hub's setting"), nil)
		opt(nui.T("Merge automatically: on"), &t)
		opt(nui.T("Merge automatically: off"), &f)
	}), "rejoin", label, "")
}
