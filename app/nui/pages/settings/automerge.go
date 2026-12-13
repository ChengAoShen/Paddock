package settings

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

const switchesKey = "hub-switches"

// autoRows is the Hub's auto-merge switch, under the idle stop: a
// member's branch merged into its lead's when it is done (GET/PUT
// /v1/reclaim). Auto-clean is in the worktree folders' card (worktrees.go). Only with full
// permission, on a source whose Hub has them and once it has answered.
func autoRows(c *ui.Context, p *nui.Page) {
	if !nui.Can(p.Workspace(), "full") {
		return
	}
	if _, ok := p.App.Backend().Source().(client.SettingsAPI); !ok {
		return
	}
	d := nui.Load(p.App, switchesKey, func(ctx context.Context, s client.Source) (client.HubSwitches, error) {
		am, ok := s.(client.SettingsAPI)
		if !ok {
			return client.HubSwitches{}, client.ErrUnsupported
		}
		return am.HubSwitches(ctx)
	})
	if !d.Ready || d.Err != nil {
		return
	}
	row := func(title, sub string, cur bool, set func(am client.SettingsAPI, ctx context.Context, on bool) error) {
		tipRow(c, title, sub, func() {
			on := nui.Chosen(p.App, switchesKey+":"+title, cur)
			if nui.Toggle(c, &on).Label(title).Changed() {
				done := nui.Choose(p.App, switchesKey+":"+title, !on, on)
				p.App.DoErr(func(ctx context.Context, s client.Source) error {
					am, ok := s.(client.SettingsAPI)
					if !ok {
						return client.ErrUnsupported
					}
					return set(am, ctx, on)
				}, func(err error) {
					done(err)
					p.App.Reload(switchesKey)
				})
			}
		})
	}
	row(nui.T("Merge members' branches into their lead's when done"),
		nui.T("A member's finished work joins its lead's branch by itself; on a conflict the lead is told."),
		d.Value.AutoMerge, func(am client.SettingsAPI, ctx context.Context, on bool) error {
			return am.SetHubSwitches(ctx, &on, nil)
		})
}
