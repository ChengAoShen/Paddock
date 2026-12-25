package board

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// quotaVM is an account on the strip: its tightest window.
type quotaVM struct {
	id, label, icon, provider string
	left                      int // percent, -1 for a balance: it has no bar
	right, foot, tip          string
}

func quotaOf(a client.Account) quotaVM {
	q, _ := nui.Tightest(a.Windows)
	v := quotaVM{id: a.ID, label: a.Label, icon: a.Icon, provider: a.Provider, left: -1, foot: nui.QuotaWindowName(q)}
	if q.Kind == "balance" {
		cur := "$"
		if q.Currency == "CNY" {
			cur = "¥"
		}
		v.right = fmt.Sprintf("%s%.0f", cur, q.Balance)
	} else {
		v.left = max(0, 100-int(q.UsedPercent+0.5))
		v.right = nui.T("{0}% left", v.left) // as Routing and Subscriptions say it
	}
	if r := nui.ResetText(q.ResetAt); r != "" {
		v.foot += " · " + r
	}
	if tip := nui.ResetTip(q.ResetAt); tip != "" {
		v.tip = a.Label + " · " + tip
	}
	return v
}

// quotaStrip is the subscriptions' quotas in a line under the board; a
// click opens Quotas.
func (b *boardView) quotaStrip() {
	k := nui.Tok()
	accts := nui.PickList(b.p, func(w *client.Workspace) []quotaVM {
		var out []quotaVM
		for _, a := range w.Accounts {
			if len(a.Windows) > 0 {
				out = append(out, quotaOf(a))
			}
		}
		return out
	})
	ui.Show(func() bool { return len(accts.Get()) > 0 }, func() {
		var strip ui.Element
		// As many accounts as keep their names whole (about 170 each): a
		// narrow window shows fewer, not six cut to "Clau…". The ones left
		// out are counted at the end ("+2"): the strip opens Quotas, where
		// they all are.
		most := ui.NewMemo(func() int {
			n := 6
			if w := strip.Size().Get().Width; w > 0 {
				n = max(2, min(6, int((w-100)/170)))
			}
			return min(n, len(accts.Get()))
		})
		nui.Glass(ui.ButtonBase().Ref(&strip).Style(style.Radius(nui.RStrip), style.Padding(10, 14), style.Gap(10), style.NoShrink(true), style.Justify(style.Start), style.Cursor(style.CursorDefault))).
			Label(nui.T("Subscription quotas")).OnClick(func() { b.p.Go("/quotas") }).Children(func() {
			ui.Text(nui.T("Quota")).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true), style.NoShrink(true))
			ui.For(func() []quotaVM { return accts.Get()[:most.Get()] }, func(v quotaVM) string { return v.id }, func(v quotaVM) {
				small := style.Of(style.FontSize(nui.FSXs), style.SingleLine(true))
				ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(4)).Tooltip(v.label).Children(func() {
					ui.Row().Style(style.Gap(4)).Children(func() {
						nui.Logo(v.icon, v.provider, 11)
						ui.Text(v.label).Style(small, style.FontWeight(600), style.TextColor(k.Text), style.Shrink(1), style.MinWidth(0))
						ui.Spacer()
						ui.Text(v.right).Style(small, style.TextColor(k.Text3), style.NoShrink(true))
					})
					if v.left >= 0 {
						nui.QuotaBar(v.left)
					} else {
						ui.Box().Style(style.Height(5)) // the foot in line with the others'
					}
					foot := ui.Text(v.foot).Style(style.FontSize(nui.FS2xs), style.TextColor(k.Text3), style.SingleLine(true))
					if v.tip != "" {
						foot.Tooltip(v.tip)
					}
				})
			})
			rest := func() int { return len(accts.Get()) - most.Get() }
			ui.Show(func() bool { return rest() > 0 }, func() {
				ui.Text(func() string { return "+" + strconv.Itoa(rest()) }).Style(style.FontSize(nui.FSXs), style.TextColor(k.Text3), style.SingleLine(true), style.NoShrink(true)).
					Tooltip(func() string { return nui.T("{0} more accounts", rest()) })
			})
		})
	})
}
