package settings

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// privacy is Network & privacy's Privacy card: masking secrets before
// they reach a vendor (the Hub's gateway does it; off by default; logs,
// diagnostics and exports are masked whatever the switch says).
func privacy(c *ui.Context, p *nui.Page, st *state) {
	group(c, nui.T("Privacy"), func() { maskRow(c, p, st) })
}

func maskRow(c *ui.Context, p *nui.Page, st *state) {
	w := p.Workspace()
	ms, can := p.App.Backend().Source().(client.SettingsAPI)
	known := w != nil && w.Mask != nil
	tipRow(c, nui.T("Mask secrets"),
		nui.T("Keys and tokens go to vendors as placeholders and come back before a tool runs; logs and exports are always masked."), func() {
			on := nui.Chosen(p.App, "settings:mask", known && *w.Mask)
			if nui.Toggle(c, &on).Label(nui.T("Mask secrets")).Disabled(!can || !known || st.busy == "mask").Changed() {
				run(p, st, "mask", func() error {
					ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					return ms.SetMask(ctx, on)
				}, nui.Choose(p.App, "settings:mask", !on, on))
			}
		})
}
