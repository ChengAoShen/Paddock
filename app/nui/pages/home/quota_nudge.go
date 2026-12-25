package home

import (
	"cmp"
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// quotaNudge reminds of quota about to be reset unused, until dismissed.
func quotaNudge(p *nui.Page) {
	dismissed := homeState(p.App).nudged
	lines := nui.PickList(p, func(w *client.Workspace) []string {
		now := time.Now()
		var lines []string
		for _, account := range w.Accounts {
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
		return lines
	})
	ui.Show(func() bool { return !dismissed.Get() && len(lines.Get()) > 0 }, func() {
		nui.Card().Style(s.Padding(10, 12), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Align(s.Start), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Gap(4), s.Grow(1), s.Shrink(1)).Children(func() {
					nui.CardTitle(nui.T("Quota resetting soon"))
					ui.For(lines, func(l string) string { return l }, func(l string) { nui.Note(l) })
				})
				nui.IconBtn("xmark", nui.T("Dismiss quota reminder"), 12).OnClick(func() { dismissed.Set(true) })
			})
			ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
				quiet := s.Of(s.MinWidth(0), s.AlignSelf(s.Start), s.Margin(0, 0, 0, -10))
				nui.Btn(nui.T("Open the plan"), "", nui.BtnGhost, nui.BtnSm).Style(quiet).OnClick(func() { p.Go("/plan") })
				b := nui.Btn(nui.T("New task"), "plus", nui.BtnGhost, nui.BtnSm).Style(quiet)
				b.OnClick(func() { p.App.OpenNew(nui.NewAt{Anchor: b.Bounds()}) })
			})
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
