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
func relaySection(p *nui.Page) {
	rs, ok := p.App.Backend().(nui.RelaySetting)
	if pf := p.App.Platform(); !ok || pf.Phone || pf.Browser {
		return
	}
	d := nui.Load(p, relayKey, func(context.Context, client.Source) (bool, error) { return rs.RelayEnabled(), nil })
	busy, err := ui.NewSignal(false), ui.NewSignal("")
	on := func() bool { return nui.Chosen(p.App, relayKey, d.Value()) }
	section(func() {
		sectHead(nui.T("Phones & remote"))
		nui.CardList(func() {
			label := nui.T("Use the relay when the phone is not on the same network")
			nui.SettingRowTip(label, "", nui.T("End-to-end encrypted. On the same network the phone connects directly."), func() {
				nui.Toggle(on, func(v bool) {
					busy.Set(true)
					err.Set("")
					done := nui.Choose(p.App, relayKey, !v, v)
					run(p, func() error { return rs.SetRelayEnabled(v) }, func(e error) {
						busy.Set(false)
						if e != nil {
							err.Set(nui.ErrText(e))
						}
						done(e)
						p.App.Reload(relayKey)
					})
				}).Label(label).Disabled(func() bool { return !d.Ready() || busy.Get() })
			})
		})
		errUnder(err)
	})
}
