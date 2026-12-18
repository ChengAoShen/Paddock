package quotas

import (
	"cmp"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/quotaview"
)

// ownOutCard is an own login kept out of the pool: the size of an
// account's card, dimmed, with who is signed in and the switch (no
// "Not in the pool" pill: 未加入 over the switch 加入额度池 said it twice).
func ownOutCard(c *ui.Context, p *nui.Page, w *client.Workspace, o client.OwnLogin, full bool) {
	k := nui.Tok(c)
	agent := quotaview.OwnAgent(o.Kind)
	// Its own height, not its row's: beside a full card it would be half empty.
	card := kit.Card(c).LineHeight(1.4).AlignSelf(ui.Start)
	card.Children(func() {
		ui.Row(c).Gap(10).Opacity(.55).Children(func() {
			kit.Avatar(c, client.IconFor(o.Provider, o.Kind), o.Provider, 30)
			ui.Column(c).MinWidth(0).Grow(1).Shrink(1).LineHeight(1.25).Children(func() {
				ui.Text(c, cmp.Or(o.Label, nui.T("Signed out"))).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Tooltip(o.Label)
				ui.Text(c, agent).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
			})
		})
		quotaview.OwnSwitch(c, p, w, o, full)
		// One line: the change of person is told by the switch's own line.
		if quotaview.OwnChange(w, o) == "" {
			note := nui.T("Paddock does not use it until it is in the pool.")
			if quotaview.OwnOnly(o.Kind) {
				note = nui.T("Paddock cannot sign in to {0} itself: this login is the way to use it.", agent)
			}
			ui.Text(c, note).FontSize(nui.FSXs).TextColor(k.Text3)
		}
	})
}

// groupLabel is the light label over a group of the list.
func groupLabel(c *ui.Context, s string) {
	nui.SectLabel(c, s).Shrink(0)
}
