package home

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// firstRun is the Overview's card while there is no conversation and no
// account in the pool yet: add one first, as a task started then would only
// fail. The first task itself is onboarding's last step, so the Overview has
// no start card of its own (0.0.23). It draws nothing on a device that may
// not start work.
func firstRun(c *ui.Context, p *nui.Page, w *client.Workspace) {
	if len(w.Tasks) > 0 || !nui.Can(w, "full") {
		return
	}
	if noAccount(w) {
		k := nui.Tok(c)
		nui.Card(c.Key("first-account")).Padding(16).Gap(10).MaxWidth(720).Children(func() {
			ui.Text(c, nui.T("Add an account first")).FontSize(nui.FSH2).Bold().TextColor(k.Text)
			nui.Faint(c, nui.T("Agents work on a subscription or an API key in the pool. Add one, then start a task."))
			if nui.Btn(c, nui.T("Add an account"), "plus", nui.BtnPrimary, nui.BtnSm).AlignSelf(ui.Start).Clicked() {
				p.Go("/quotas?add=1")
			}
		})
	}
}

// noAccount: the pool has no account at all, no subscription, no key and
// none of the person's own sign-ins (a pooled one is in w.Accounts too).
func noAccount(w *client.Workspace) bool {
	if len(w.Accounts) > 0 {
		return false
	}
	for _, o := range w.OwnLogins {
		if o.Pooled && o.Account != "" {
			return false
		}
	}
	return true
}
