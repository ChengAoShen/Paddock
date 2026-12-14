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
func timeZone(c *ui.Context, p *nui.Page) {
	w := p.Workspace()
	if w == nil || w.MyZone == "" {
		return // a Hub without the setting
	}
	group(c, nui.T("Time"), func() {
		nui.SettingRowTip(c, nui.T("My time zone"), "", nui.T("Used for new plans on every device. Plans already made keep their own time zone."), func() {
			tz := w.MyZone
			el := nui.Dropdown(c, &tz, nui.ZoneOptions(w.MyZone, client.DeviceZone()), nui.DropdownOpts{}).Disabled(!nui.Can(w, "full"))
			if el.Changed() && tz != w.MyZone && tz != "" {
				p.App.DoErr(func(ctx context.Context, s client.Source) error {
					api, ok := s.(client.WorkspaceAPI)
					if !ok {
						return nil
					}
					_, err := api.SetTimeZone(ctx, tz)
					return err
				}, func(error) { p.App.Refresh() })
			}
		})
	})
}
