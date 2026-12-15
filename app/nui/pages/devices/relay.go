package devices

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

const relayKey = "devices:relay"

// relaySection is the relay of this computer's Hub, on Devices › Phones
// (desktop): on by default, off for the local network and private
// networks only. On the same local network a phone connects directly
// either way.
func relaySection(c *ui.Context, p *nui.Page, st *state) {
	rs, ok := p.App.Backend().(nui.RelaySetting)
	pf := p.App.Platform()
	if !ok || pf.Phone || pf.Browser {
		return
	}
	d := nui.Load(p.App, relayKey, func(context.Context, client.Source) (bool, error) { return rs.RelayEnabled(), nil })
	ui.Column(c).Margin(22, 0, 0, 0).Children(func() {
		nui.SectLabel(c, nui.T("Phones & remote")).Margin(4, 0, 8, 0)
		nui.CardList(c, func() {
			label := nui.T("Use the relay when the phone is not on the same network")
			nui.SettingRowTip(c, label, "", nui.T("End-to-end encrypted. On the same network the phone connects directly."), func() {
				on := nui.Chosen(p.App, relayKey, d.Value)
				if nui.Toggle(c, &on).Label(label).Disabled(!d.Ready || st.relayBusy).Changed() {
					st.relayBusy, st.relayErr = true, ""
					done := nui.Choose(p.App, relayKey, !on, on)
					nui.Async(func() {
						err := rs.SetRelayEnabled(on)
						p.App.Update(func() {
							st.relayBusy = false
							if err != nil {
								st.relayErr = nui.ErrText(err)
							}
							done(err)
							p.App.Reload(relayKey)
						})
					})
				}
			})
		})
		if st.relayErr != "" {
			nui.ErrorText(c, st.relayErr).Margin(8, 0, 0, 0)
		}
	})
}
