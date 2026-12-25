package quotas

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/quotaview"
)

// The pool at a glance (SPEC §6, prototype VIEWS.quota): the average
// left of the 5-hour and weekly windows, and the tightest account.

// windowLeft is what is left, in percent, of a's whole-plan window of
// kind ("5h", "week"); ok is false when it has none.
func windowLeft(a client.Account, kind string, now time.Time) (left int, reset time.Time, ok bool) {
	for _, q := range a.Windows {
		q = q.Current(now)
		if q.Kind == kind && q.Scope == "" {
			return max(0, 100-int(q.UsedPercent+0.5)), q.ResetAt, true
		}
	}
	return 0, time.Time{}, false
}

// tightLeft is what is left of a's fullest window (no balance); ok is
// false when it has no window.
func tightLeft(a client.Account) (left int, q client.QuotaWindow, ok bool) {
	q, ok = nui.Tightest(a.Windows)
	if !ok {
		return 0, q, false
	}
	return max(0, 100-int(q.UsedPercent+0.5)), q, true
}

// poolSummary is the summary's figures: the averages (-1 for none) and
// the tightest account (nil for none).
type poolSummary struct {
	avg5h, avgWeek int
	tight          *client.Account
	tightWin       client.QuotaWindow
	tightLeft      int
}

func summarize(accts []client.Account, now time.Time) poolSummary {
	out := poolSummary{avg5h: -1, avgWeek: -1}
	avg := func(kind string) int {
		sum, n := 0, 0
		for _, a := range accts {
			if l, _, ok := windowLeft(a, kind, now); ok {
				sum, n = sum+l, n+1
			}
		}
		if n == 0 {
			return -1
		}
		return (sum + n/2) / n
	}
	out.avg5h, out.avgWeek = avg("5h"), avg("week")
	for i := range accts {
		if l, q, ok := tightLeft(accts[i]); ok && (out.tight == nil || l < out.tightLeft) {
			out.tight, out.tightWin, out.tightLeft = &accts[i], q, l
		}
	}
	return out
}

// glance is what the summary card says.
type glance struct {
	avg5h, avgWeek string
	tight, line    string
	low            bool
	renewal        string
}

func glanceOf(w *client.Workspace) glance {
	now := time.Now()
	sum := summarize(w.Accounts, now)
	if sum.tight == nil {
		return glance{}
	}
	pct := func(v int) string {
		if v < 0 {
			return "—"
		}
		return fmt.Sprintf("%d%%", v)
	}
	g := glance{avg5h: pct(sum.avg5h), avgWeek: pct(sum.avgWeek), tight: nui.T("{0} · {1} {2}%", sum.tight.Label, nui.QuotaWindowName(sum.tightWin), sum.tightLeft),
		line: nui.ResetText(sum.tightWin.ResetAt), low: kit.QuotaLevel(sum.tightLeft) == nui.ToneError}
	if kit.QuotaLevel(sum.tightLeft) != nui.ToneOK {
		if g.line != "" {
			g.line += nui.T("; ")
		}
		g.line += nui.T("new work goes to other accounts first")
	}
	if a, ok := nextRenewal(w.Accounts, now); ok {
		g.renewal = quotaview.RenewText(a) + " · " + a.Label
	}
	return g
}

// summaryCard is the card over the grid: the two averages, the tightest
// account with its window and reset. Nothing when no account has a
// window.
func (p *page) summaryCard() {
	ui.DynamicOn(nui.Pick(p.Page, glanceOf).Get, func(g glance) {
		if g.tight == "" {
			return
		}
		k := nui.Tok()
		one := s.SingleLine(true)
		label := func(text string) { ui.Text(text).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), one) }
		figure := func(name, v string) {
			ui.Column().Style(s.Gap(2), s.NoShrink(true)).Children(func() {
				label(name)
				ui.Text(v).Style(s.FontSize(28), s.FontWeight(750), s.TextColor(k.Text), one)
			})
		}
		kit.Card().Style(s.Padding(16, 22), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(40), s.Align(s.Center)).Children(func() {
				figure(nui.T("5h average left"), g.avg5h)
				figure(nui.T("Week average left"), g.avgWeek)
				ui.Column().Style(s.Gap(2), s.MinWidth(0), s.Shrink(1)).Children(func() {
					label(nui.T("Tightest"))
					col := k.Text
					if g.low {
						col = nui.ToneFG(nui.ToneError)
					}
					ui.Text(g.tight).Style(s.FontSize(17), s.FontWeight(700), s.TextColor(col), one)
					if g.line != "" {
						ui.Text(g.line).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), one)
					}
				})
				if g.renewal != "" {
					ui.Spacer()
					ui.Column().Style(s.Gap(2), s.Align(s.End), s.NoShrink(true)).Children(func() {
						label(nui.T("Next renewal"))
						ui.Text(g.renewal).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), one)
					})
				}
			})
		})
	})
}

// nextRenewal is the account whose plan renews next, today or later, by
// the day the person entered; ok is false when none has one.
func nextRenewal(accts []client.Account, now time.Time) (client.Account, bool) {
	today := now.Format("2006-01-02")
	var best client.Account
	for _, a := range accts {
		if a.Renews != "" && a.Renews >= today && (best.Renews == "" || a.Renews < best.Renews) {
			best = a
		}
	}
	return best, best.Renews != ""
}

// cardState is an account's pill: resting or failing first, else how
// much its tightest window has left (充足 / 偏紧 / 快用完, kit.QuotaLevel's
// bounds). A Claude sign-in that ran out is not failing: the account
// still serves (Claude Code renews it on its next run), only its usage
// is not read for now, so its pill is a neutral one, not the red.
func cardState(a client.Account) (string, kit.State) {
	switch {
	case quotaview.Resting(a):
		return nui.T("Resting"), kit.Wait
	case quotaview.SignInExpired(a):
		return nui.T("Usage not read"), kit.Idle
	case a.Error != "":
		return nui.T("Error"), kit.Err
	}
	l, _, ok := tightLeft(a)
	if !ok {
		return nui.T("Available"), kit.Run
	}
	switch kit.QuotaLevel(l) {
	case nui.ToneError:
		return nui.T("Almost used up"), kit.Err
	case nui.ToneWarn:
		return nui.T("Getting tight"), kit.Wait
	}
	return nui.T("Plenty"), kit.Run
}
