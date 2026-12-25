package routing

import (
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// phoneRow is a row of the phone's flow: an account (who is ""), or who
// sent it requests and to which model.
type phoneRow struct {
	key, icon, label string
	who, model       string
	n, left          int // left: percent of the account's tightest window, -1 for none
	share            float32
	first            bool
}

// phoneRows are the accounts, busiest first, each with those who used it.
func phoneRows(w *client.Workspace, window string) []phoneRow {
	if w.Flow == nil {
		return nil
	}
	type acct struct {
		phoneRow
		lines []phoneRow
	}
	var order []*acct
	for _, e := range w.Flow.Windows[window] {
		if e.Refused || e.Requests == 0 {
			continue
		}
		id := e.Provider + "/" + e.AccountID
		i := slices.IndexFunc(order, func(a *acct) bool { return a.key == id })
		if i < 0 {
			ac := &acct{phoneRow: phoneRow{key: id, label: e.Account, icon: client.IconFor(e.Provider, e.Upstream), left: -1}}
			if j := slices.IndexFunc(w.Accounts, func(a client.Account) bool { return a.ID == id }); j >= 0 {
				a := &w.Accounts[j]
				ac.label, ac.icon = a.Label, a.Icon
				if q, ok := client.TightestQuota(a, time.Now()); ok {
					ac.left = max(0, 100-int(q.UsedPercent+0.5))
				}
			}
			if ac.label == "" {
				ac.label = e.Provider
			}
			i, order = len(order), append(order, ac)
		}
		ac := order[i]
		ac.n += e.Requests
		model := e.Upstream
		if model == "" {
			model = e.Model
		}
		who := askedBy(w, e.Session)
		if j := slices.IndexFunc(ac.lines, func(l phoneRow) bool { return l.who == who && l.model == model }); j >= 0 {
			ac.lines[j].n += e.Requests
		} else {
			ac.lines = append(ac.lines, phoneRow{key: id + "|" + who + "|" + model, who: who, model: model, n: e.Requests})
		}
	}
	slices.SortStableFunc(order, func(a, b *acct) int { return b.n - a.n })
	most := 1
	for _, ac := range order {
		for _, l := range ac.lines {
			most = max(most, l.n)
		}
	}
	var out []phoneRow
	for i, ac := range order {
		ac.first = i == 0
		out = append(out, ac.phoneRow)
		slices.SortStableFunc(ac.lines, func(a, b phoneRow) int { return b.n - a.n })
		for _, l := range ac.lines {
			l.share = float32(l.n) / float32(most)
			out = append(out, l)
		}
	}
	return out
}

// phoneFlow is the flow on a phone (SPEC §7, the prototype's routeList):
// the accounts, busiest first, each with what is left of its tightest
// window and, under it, who sent it requests and to which model.
func (p *page) phoneFlow() {
	k := nui.Tok()
	rows := nui.PickList(p.Page, func(w *client.Workspace) []phoneRow { return phoneRows(w, p.window.Get()) })
	num := s.Of(s.FontSize(nui.FSXs), s.TextColor(k.Text2), s.NoShrink(true))
	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() { nui.Faint(nui.T("Nothing routed yet. The lines show where requests would go.")) }, func() {
		ui.Column().Style(s.Gap(4), s.Margin(10, 0, 0, 0)).Children(func() {
			ui.For(rows, func(r phoneRow) string { return r.key }, func(r phoneRow) {
				if r.who != "" {
					kit.Row().Style(s.Padding(0, 0, 0, 26)).Children(func() {
						ui.Text(r.who).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text), s.SingleLine(true), s.Width(90), s.NoShrink(true))
						ui.Text(r.model).Style(s.Font(nui.Mono), s.FontSize(nui.FS2xs), s.TextColor(k.Text3), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
						nui.FillBar(r.share, k.Accent.Alpha(.6), 4).Style(s.Width(48), s.NoShrink(true))
						ui.Text(strconv.Itoa(r.n)).Style(num, s.Width(28), s.TextAlign(s.End))
					})
					return
				}
				row := kit.Row()
				if !r.first {
					row.Style(s.Margin(8, 0, 0, 0))
				}
				row.Children(func() {
					kit.Avatar(r.icon, r.label, 18)
					ui.Text(r.label).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
					ui.Text(nui.T("{0} requests", r.n)).Style(num)
					if r.left >= 0 {
						col := k.Text3
						if kit.QuotaLevel(r.left) == nui.ToneError {
							col = nui.ToneFG(nui.ToneError)
						}
						ui.Text(nui.T("{0}% left", r.left)).Style(num, s.TextColor(col))
					}
				})
			})
		})
	})
}
