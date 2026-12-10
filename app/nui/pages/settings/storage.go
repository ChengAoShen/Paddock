package settings

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

const storageKey = "housekeeping-storage"

// storage is the Hub's disk use (GET /v1/housekeeping/storage) with
// "Clean up now": finished members' clean, merged worktrees asleep a week
// and old temporary copies go at once, as the daily sweep does. Only on a
// source whose Hub does it, once it has answered.
func storage(c *ui.Context, p *nui.Page) {
	if _, ok := p.App.Backend().Source().(client.Housekeeper); !ok {
		return
	}
	d := nui.Load(p.App, storageKey, func(ctx context.Context, s client.Source) (client.Storage, error) {
		hk, ok := s.(client.Housekeeper)
		if !ok {
			return client.Storage{}, client.ErrUnsupported
		}
		return hk.Storage(ctx)
	})
	if !d.Ready || d.Err != nil {
		return
	}
	u := d.Value
	nui.GroupHead(c, nui.T("Storage"))
	nui.CardList(c, func() {
		nui.SettingRow(c, nui.T("Worktrees"), nui.T("{0} on this machine", u.WorktreeCount), func() { nui.Faint(c, nui.Bytes(u.Worktrees)) })
		nui.SettingRow(c, nui.T("Conversation logs"), "", func() { nui.Faint(c, nui.Bytes(u.Sessions)) })
		nui.SettingRow(c, nui.T("Deliverables and attachments"), "", func() { nui.Faint(c, nui.Bytes(u.Deliverables)) })
		nui.SettingRow(c, nui.T("Temporary files"), "", func() { nui.Faint(c, nui.Bytes(u.Temp)) })
		nui.SettingRow(c, nui.T("Clean up now"),
			nui.T("Removes finished members' worktrees that are clean, merged and asleep for a week (their branches stay), and temporary files older than a week. Paddock also does this daily."),
			func() {
				if nui.Btn(c, nui.T("Clean up now"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					p.App.Do(func(ctx context.Context, s client.Source) error {
						hk, ok := s.(client.Housekeeper)
						if !ok {
							return client.ErrUnsupported
						}
						_, err := hk.CleanUp(ctx)
						return err
					}, func() { p.App.Reload(storageKey) })
				}
			})
	})
}
