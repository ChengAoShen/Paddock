package home

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// firstRun is the Overview's card while there is no conversation yet: with
// no account in the pool, add one first, as a task started then would only
// fail; else start the first task (B16: onboarding's last step can be
// skipped). It draws nothing on a device that may not start work.
func firstRun(p *nui.Page) {
	type step struct{ shows, account bool }
	ui.DynamicOn(func() step {
		w := p.Workspace()
		if w == nil || len(w.Tasks) > 0 || !nui.Can(w, "full") {
			return step{}
		}
		return step{true, noAccount(w)}
	}, func(now step) {
		switch {
		case !now.shows:
		case now.account:
			startCard(nui.T("Add an account first"), nui.T("Agents work on a subscription or an API key in the pool. Add one, then start a task."),
				nui.T("Add an account"), func(ui.Rect) { p.Go("/quotas?add=1") })
		default:
			startCard(nui.T("Start your first task"), nui.T("Pick a project, say what to do, and an agent gets to work. Everything it does shows up here."),
				nui.T("New task"), func(at ui.Rect) { p.App.OpenNew(nui.NewAt{Anchor: at}) })
		}
	})
}

// startCard is a step to take first: what it is, why, and its button; do
// takes the button's place in the window.
func startCard(title, why, button string, do func(at ui.Rect)) {
	nui.Card().Style(s.Padding(16), s.Gap(10), s.MaxWidth(720)).Children(func() {
		ui.Text(title).Style(s.FontSize(nui.FSH2), s.FontWeight(s.Bold), s.TextColor(nui.Tok().Text))
		nui.Faint(why)
		b := nui.Btn(button, "plus", nui.BtnPrimary, nui.BtnSm).Style(s.AlignSelf(s.Start))
		b.OnClick(func() { do(b.Bounds()) })
	})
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
