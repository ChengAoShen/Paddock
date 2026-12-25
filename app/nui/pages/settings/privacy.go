package settings

import (
	"context"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// privacy is Network & privacy's Privacy card: masking secrets before
// they reach a vendor (the Hub's gateway does it; off by default; logs,
// diagnostics and exports are masked whatever the switch says).
func (p *page) privacy() {
	known := func() bool { w := p.Workspace(); return w != nil && w.Mask != nil }
	at := choice[bool]{p, "settings:mask", func() bool { return known() && *p.Workspace().Mask }}
	group(nui.T("Privacy"), func() {
		label := nui.T("Mask secrets")
		tipRow(label, nui.T("Keys and tokens go to vendors as placeholders and come back before a tool runs; logs and exports are always masked."), func() {
			nui.Toggle(at.get, func(on bool) {
				api := p.App.Backend().Source().(client.SettingsAPI)
				p.run("mask", func() error {
					ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					return api.SetMask(ctx, on)
				}, nui.Choose(p.App, at.key, !on, on))
			}).Label(label).Disabled(func() bool { return !has[client.SettingsAPI](p) || !known() || p.busy.Get() == "mask" })
		})
	})
}
