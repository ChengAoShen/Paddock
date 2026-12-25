package session

import (
	"context"

	"paddock/app/client"
	"paddock/app/nui"
)

// autoMergeItem is a team lead's "Merge into lead" in the ⋯'s More: the
// team's auto-merge, one line with a submenu (follow the Hub's setting, on,
// off; the one in force checked), PUT /v1/teams/{id}/auto-merge.
func (cv *convo) autoMergeItem(m *nui.Menu, label string) {
	if _, ok := cv.app.Backend().Source().(client.TeamAPI); !ok {
		return
	}
	task := cv.d().Task
	cur := task.AutoMerge
	m.Submenu(label, func(m *nui.Menu) {
		opt := func(name string, want *bool) {
			on := (cur == nil) == (want == nil) && (cur == nil || *cur == *want)
			m.Item(name).Checked(on).OnClick(func() {
				if on {
					return
				}
				cv.app.Do(func(ctx context.Context, src client.Source) error {
					t, err := teamOps(src)
					if err != nil {
						return err
					}
					return t.SetTeamAutoMerge(ctx, task.ID, want)
				}, nil)
			})
		}
		t, f := true, false
		opt(nui.T("Merge automatically: follow the Hub's setting"), nil)
		opt(nui.T("Merge automatically: on"), &t)
		opt(nui.T("Merge automatically: off"), &f)
	}).Icon("rejoin")
}
