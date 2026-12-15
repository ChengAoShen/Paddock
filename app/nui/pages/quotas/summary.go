package quotas

import (
	"time"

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
	s := poolSummary{avg5h: -1, avgWeek: -1}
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
	s.avg5h, s.avgWeek = avg("5h"), avg("week")
	for i := range accts {
		if l, q, ok := tightLeft(accts[i]); ok && (s.tight == nil || l < s.tightLeft) {
			s.tight, s.tightWin, s.tightLeft = &accts[i], q, l
		}
	}
	return s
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

// cardWindowName is a window's name on a card: "5 hours" and "This week"
// for the whole plan's (the prototype's 5 小时 / 本周), else its own.
func cardWindowName(q client.QuotaWindow) string {
	if q.Scope == "" {
		switch q.Kind {
		case "5h":
			return nui.T("5 hours")
		case "week":
			return nui.T("This week")
		}
	}
	return nui.QuotaWindowName(q)
}

// cardState is an account's pill: resting or failing first, else how
// much its tightest window has left (充足 / 偏紧 / 快用完, kit.QuotaLevel's
// bounds).
func cardState(a client.Account) (string, kit.State) {
	switch {
	case quotaview.Resting(a):
		return nui.T("Resting"), kit.Wait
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
