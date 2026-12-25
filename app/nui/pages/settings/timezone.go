package settings

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// timeZone is 我的时区: the person's one zone, on the Hub, that new plans
// on every device default to. Changing it moves no plan already made
// (each keeps its own zone); the calendar stays in this device's time.
func (p *page) timeZone() {
	mine := nui.Pick(p.Page, func(w *client.Workspace) string { return w.MyZone })
	// none on a Hub without the setting
	ui.Show(func() bool { return mine.Get() != "" }, func() {
		group(nui.T("Time"), func() {
			tipRow(nui.T("My time zone"), nui.T("Used for new plans on every device. Plans already made keep their own time zone."), func() {
				nui.ZonePicker(mine, nui.AllZoneOptions(mine.Peek(), client.DeviceZone()), 240, func(tz string) {
					if tz == "" || tz == mine.Peek() {
						return
					}
					p.App.DoErr(func(ctx context.Context, src client.Source) error {
						api, ok := src.(client.WorkspaceAPI)
						if !ok {
							return nil
						}
						_, err := api.SetTimeZone(ctx, tz)
						return err
					}, func(error) { p.App.Refresh() })
				}).Disabled(func() bool { return !nui.Can(p.Workspace(), "full") })
			})
		})
	})
}
