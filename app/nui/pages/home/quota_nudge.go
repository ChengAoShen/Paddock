package home

import (
	"cmp"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func quotaNudge(c *ui.Context, p *nui.Page, accounts []client.Account) {
	dismissed := nui.StateOf[bool](p.App, "home.quota-nudge-dismissed", nil)
	if *dismissed {
		return
	}
	now := time.Now()
	var lines []string
	for _, account := range accounts {
		if !account.IdleExpiring {
			continue
		}
		window := expiringWindow(account.Windows, now)
		if window.ResetAt.IsZero() {
			continue
		}
		name := cmp.Or(account.Label, account.Provider, account.ID)
		left := fmt.Sprintf("%.0f", max(0, min(100, 100-window.UsedPercent)))
		lines = append(lines, nui.T("{0} has {1}% left ({2})", name, left, nui.ResetWhen(window.ResetAt, now, false)))
	}
	if len(lines) == 0 {
		return
	}

	nui.Card(c).Padding(10, 12).Gap(6).Children(func() {
		ui.Row(c).AlignItems(ui.Start).Gap(8).Children(func() {
			ui.Column(c).Gap(4).Grow(1).Shrink(1).Children(func() {
				nui.CardTitle(c, nui.T("Quota resetting soon"))
				for _, line := range lines {
					nui.Note(c, line)
				}
			})
			if nui.IconBtn(c, "xmark", nui.T("Dismiss quota reminder"), 12).Clicked() {
				*dismissed = true
			}
		})
		ui.Row(c).Wrap().Gap(6).Children(func() {
			link(c, nui.T("Open schedule"), "/plan", p)
			if nui.Btn(c, nui.T("New task"), "", nui.BtnGhost, nui.BtnSm).MinWidth(0).AlignSelf(ui.Start).MarginLeft(-10).Tooltip(nui.T("New task")).Clicked() {
				p.App.OpenNew(nui.NewAt{})
			}
		})
	})
}

// Select the same account-wide window as the gateway's expiring quota score.
// The account flag itself is set by the gateway.
func expiringWindow(windows []client.QuotaWindow, now time.Time) client.QuotaWindow {
	var best client.QuotaWindow
	bestRate := -1.0
	for _, w := range windows {
		if w.Kind == "balance" || w.Scope != "" || !w.ResetAt.After(now) {
			continue
		}
		rate := max(100-w.UsedPercent, 0) / max(w.ResetAt.Sub(now).Hours(), 0.1)
		if rate > bestRate {
			best, bestRate = w, rate
		}
	}
	return best
}
