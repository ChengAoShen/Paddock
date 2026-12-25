package nui

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// QuotaLevel is how much of a window is left, as its bar's color says:
// at least 50% green, 25–50 orange, under 25 red. The one place these
// bounds are set: every quota in the app is colored by it.
func QuotaLevel(left int) Tone {
	switch {
	case left >= 50:
		return ToneOK
	case left >= 25:
		return ToneWarn
	}
	return ToneError
}

// QuotaBar is the one bar of what is left of a window (.bar): 5 high,
// percent left 0…100, colored by QuotaLevel, as wide as there is room
// (give it a Width for a narrow one). kit.QuotaLine is it with its name
// over it, QuotaBars a row each.
func QuotaBar(left int) ui.Element {
	left = max(0, min(100, left))
	return FillBar(float32(left)/100, ToneDot(QuotaLevel(left)), 5).Style(s.Grow(1), s.MinWidth(24))
}

// QuotaBars is every quota window of an account (5h, week, week · Opus,
// month…), one a row: its name, a thin bar of what is left, the percent
// left and when it resets. compact says them on one line instead:
// "5h 62% · 周 30%".
func QuotaBars(a client.Account, compact bool) ui.Element {
	if compact {
		return ui.Text(QuotaLine(a)).Style(s.FontSize(FSXs), s.TextColor(Tok().Text2), s.SingleLine(true))
	}
	return QuotaBarsWith(a, a.RestUntil.After(time.Now()))
}

// QuotaLine is an account's windows on one line, what is left of each:
// "5h 62% · Week 30%"; "" with none.
func QuotaLine(a client.Account) string {
	now := time.Now()
	var parts []string
	for _, q := range a.Windows {
		q = q.Current(now)
		if q.Kind == "balance" {
			parts = append(parts, QuotaWindowName(q)+" "+balanceText(q))
			continue
		}
		left := max(0, 100-int(q.UsedPercent+0.5))
		parts = append(parts, fmt.Sprintf("%s %d%%", QuotaWindowName(q), left))
	}
	return strings.Join(parts, " · ")
}

// QuotaBarsWith is QuotaBars (not compact) of an account resting or not.
func QuotaBarsWith(a client.Account, rest bool) ui.Element {
	return ui.Column().Style(s.Gap(6)).Children(func() {
		for _, q := range a.Windows {
			quotaRow(q, a, rest)
		}
	})
}

func balanceText(q client.QuotaWindow) string {
	cur := "$"
	if q.Currency == "CNY" {
		cur = "¥"
	}
	return fmt.Sprintf("%s%.2f", cur, q.Balance)
}

// quotaRow is one usage window on one line: its name, the bar, the
// percent, and when it resets. A row too narrow for the time says it on a
// line of its own, under the bar. A balance is its name and the amount.
func quotaRow(q client.QuotaWindow, a client.Account, rest bool) {
	const nameW = 64
	k := Tok()
	q = q.Current(time.Now())
	name := QuotaWindowName(q)
	if q.Kind == "balance" {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.FontSize(FSSm), s.TextColor(k.Text)).Children(func() {
			ui.Text(name).Style(s.Grow(1))
			ui.Text(balanceText(q)).Style(s.FontWeight(s.Bold))
		})
		return
	}
	// What is left, as Routing says it (the bar empties as it is used).
	pct := int(q.UsedPercent + 0.5)
	left := max(0, 100-pct)
	reset, tip := ResetText(q.ResetAt), ResetTip(q.ResetAt)
	barTip := reset
	if pct >= 100 && rest {
		reset, tip = RecoverText(a.RestUntil), RecoverTip(a.RestUntil)
		barTip = reset + T(", switched to the next")
	}
	row := ui.Row().Style(s.Gap(8), s.Align(s.Center), s.FontSize(FSSm), s.TextColor(k.Text))
	size := row.Size()
	narrow := func() bool { w := size.Get().Width; return w > 0 && w < 240 }
	said := func(at s.Attr) {
		Faint(reset).Style(s.SingleLine(true), at).Tooltip(tip)
	}
	row.Children(func() {
		ui.Text(name).Style(s.SingleLine(true), s.Width(nameW), s.NoShrink(true))
		QuotaBar(left).Tooltip(barTip)
		ui.Text(T("{0}% left", left)).Style(s.FontWeight(s.Bold), s.SingleLine(true), s.Width(72), s.TextAlign(s.End))
		// As wide as its words ("resets Sat 03:00"), never cut.
		ui.Show(func() bool { return !narrow() }, func() { said(s.Of(s.MinWidth(108), s.NoShrink(true))) })
	})
	ui.Show(func() bool { return narrow() && reset != "" }, func() { said(s.Margin(-4, 0, 0, nameW+8)) })
}
