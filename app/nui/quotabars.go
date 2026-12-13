package nui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// QuotaBarsOpts adjust QuotaBarsWith: the bars' color (the vendor's, as
// the quotas card paints them; the accent when zero) and whether the
// account rests (a used-up window then says when it is back).
type QuotaBarsOpts struct {
	Color ui.Color
	Rest  bool
	// NameW is the width of the windows' names (60, the quotas card's,
	// when zero; QuotaBars gives them room for "5 小时窗口").
	NameW float32
	// ColorOf, when set, colors each bar by the percent left instead
	// (kit.QuotaColor: the one place the levels are set).
	ColorOf func(left int) ui.Color
}

// QuotaBars is every quota window of an account (5h, week, week · Opus,
// month…), one a row: its name, a thin bar of what is left, the percent
// left and when it resets. compact says them on one line instead:
// "5h 62% · 周 30%".
func QuotaBars(c *ui.Context, a client.Account, compact bool) ui.Element {
	if compact {
		return ui.Text(c, QuotaLine(a)).FontSize(FSXs).TextColor(Tok(c).Text2).SingleLine()
	}
	return QuotaBarsWith(c, a, QuotaBarsOpts{Rest: !a.RestUntil.IsZero() && a.RestUntil.After(time.Now()), NameW: 80})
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

// QuotaBarsWith is QuotaBars (not compact) in o's color and rest.
func QuotaBarsWith(c *ui.Context, a client.Account, o QuotaBarsOpts) ui.Element {
	if o.Color == (ui.Color{}) {
		o.Color = Tok(c).Accent
	}
	if o.NameW == 0 {
		o.NameW = 60
	}
	return ui.Column(c).Gap(6).Children(func() {
		for i, q := range a.Windows {
			col := o.Color
			if o.ColorOf != nil {
				cur := q.Current(time.Now())
				col = o.ColorOf(max(0, 100-int(cur.UsedPercent+0.5)))
			}
			quotaRow(c.Key(i), q, a, col, o.Rest, o.NameW, o.ColorOf != nil)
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
func quotaRow(c *ui.Context, q client.QuotaWindow, a client.Account, color ui.Color, rest bool, nameW float32, exact bool) {
	k := Tok(c)
	q = q.Current(time.Now())
	row := ui.Row(c).Gap(8).AlignItems(ui.Center)
	narrow := row.LayoutBounds().W > 0 && row.LayoutBounds().W < 240
	row.Children(func() {
		name := QuotaWindowName(q)
		if q.Kind == "balance" {
			ui.Text(c, name).FontSize(FSSm).TextColor(k.Text).Grow(1)
			ui.Text(c, balanceText(q)).FontSize(FSSm).Bold().TextColor(k.Text)
			return
		}
		// What is left, as Routing says it (the bar empties as it is used).
		pct := int(q.UsedPercent + 0.5)
		left := max(0, 100-pct)
		bar := color.Mix(k.Text, .28)
		if exact {
			bar = color
		}
		if pct >= 100 {
			bar = k.Orange
		}
		reset, tip := ResetText(q.ResetAt), ResetTip(q.ResetAt)
		barTip := reset
		if pct >= 100 && rest {
			reset, tip = RecoverText(a.RestUntil), RecoverTip(a.RestUntil)
			barTip = reset + T(", switched to the next")
		}
		ui.Text(c, name).FontSize(FSSm).TextColor(k.Text).SingleLine().Width(nameW).Shrink(0)
		FillBar(c, float32(left)/100, bar, 6).Grow(1).MinWidth(24).Tooltip(barTip)
		ui.Text(c, T("{0}% left", left)).FontSize(FSSm).Bold().TextColor(k.Text).SingleLine().Width(72).TextAlign(ui.End)
		if !narrow {
			// As wide as its words ("resets Sat 03:00"), never cut.
			ui.Text(c, reset).FontSize(FSXs).TextColor(k.Text3).SingleLine().MinWidth(108).Shrink(0).Tooltip(tip)
		}
	})
	if narrow && q.Kind != "balance" {
		if reset := ResetText(q.ResetAt); reset != "" {
			tip := ResetTip(q.ResetAt)
			if int(q.UsedPercent+0.5) >= 100 && rest {
				reset, tip = RecoverText(a.RestUntil), RecoverTip(a.RestUntil)
			}
			ui.Text(c, reset).FontSize(FSXs).TextColor(k.Text3).SingleLine().MarginLeft(nameW + 8).MarginTop(-4).Tooltip(tip)
		}
	}
}
