package session

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// autoMergeItem is a team lead's "Auto-merge" line in the ⋯: follow the
// Hub's setting, on, or off for this team (PUT /v1/teams/{id}/auto-merge).
// The Hub's own setting is Settings › Teams.
func autoMergeItem(m *ui.Menu, p *nui.Page, d *client.SessionDetail) {
	if _, ok := p.App.Backend().Source().(client.AutoMerger); !ok {
		return
	}
	cur := d.Task.AutoMerge
	label := nui.T("Auto-merge: follow the Hub")
	switch {
	case cur == nil:
	case *cur:
		label = nui.T("Auto-merge: on for this team")
	default:
		label = nui.T("Auto-merge: off for this team")
	}
	nui.MenuLine(m.Submenu(label, func(m *ui.Menu) {
		opt := func(name string, want *bool) {
			checked := (cur == nil) == (want == nil) && (cur == nil || *cur == *want)
			if nui.MenuLine(m.Item(name).Checked(checked), "", name, "").Chosen() && !checked {
				p.App.Do(func(ctx context.Context, s client.Source) error {
					am, ok := s.(client.AutoMerger)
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
	}), "rejoin", label, nui.T("Merge members' branches into this lead's when done"))
}
