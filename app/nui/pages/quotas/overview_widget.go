package quotas

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/quotaview"
)

// The quota widget on the Overview (SPEC §2.1): at 1×1 the tightest
// account's percent left, its name and which window; narrow, each account
// on three lines (name; the 5-hour bar; the weekly bar); three columns
// and three rows wide and up, the pool's averages on top.

func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "quota", Name: func() string { return nui.T("Quota") },
		Icon: "data_usage", Color: s.Hex("#0a66e4"), Page: "/quotas",
		Sizes: [][2]int{{1, 1}, {2, 1}, {2, 3}, {4, 3}},
		Extra: ovQuotaExtra,
		Draw:  ovQuotaWidget,
	})
}

// ovAcc is an account's two windows, as percent left (-1: no such window).
type ovAcc struct {
	a          client.Account
	h5, wk     int
	r5, rw     time.Time
	tightest   int
	tightName  string
	tightReset time.Time
}

// ovAccounts are the accounts with a 5-hour or weekly window, tightest
// first.
func ovAccounts(w *client.Workspace, now time.Time) []ovAcc {
	var out []ovAcc
	for _, a := range w.Accounts {
		o := ovAcc{a: a, h5: -1, wk: -1}
		for _, q := range a.Windows {
			if q.Scope != "" {
				continue
			}
			q = q.Current(now)
			left := int(max(0, min(100, 100-q.UsedPercent)) + .5)
			switch q.Kind {
			case "5h":
				o.h5, o.r5 = left, q.ResetAt
			case "week", "weekly":
				o.wk, o.rw = left, q.ResetAt
			}
		}
		if o.h5 < 0 && o.wk < 0 {
			continue
		}
		o.tightest, o.tightName, o.tightReset = o.wk, nui.T("This week"), o.rw
		if o.h5 >= 0 && (o.wk < 0 || o.h5 <= o.wk) {
			o.tightest, o.tightName, o.tightReset = o.h5, nui.T("5 hours"), o.r5
		}
		out = append(out, o)
	}
	slices.SortStableFunc(out, func(a, b ovAcc) int { return a.tightest - b.tightest })
	return out
}

// tightLine is the 1×1's second line: which window is the tightest, said
// whole ("5 小时剩余 · 最紧", not "剩 周窗口 · 最紧").
func tightLine(o ovAcc) string {
	if o.tightest == o.h5 && o.h5 >= 0 {
		return nui.T("5h window left · tightest")
	}
	return nui.T("This week left · tightest")
}

func ovName(a client.Account) string { return cmp.Or(a.Label, a.Provider, a.ID) }

func ovReset(at, now time.Time) string {
	if at.IsZero() {
		return nui.T("not in use")
	}
	return nui.ResetWhen(at, now, false)
}

func ovQuotaExtra(p *nui.Page, _ *client.Workspace, _, _ int) {
	nui.ShownLine(nui.Pick(p, func(w *client.Workspace) string {
		if accs := ovAccounts(w, time.Now()); len(accs) > 0 {
			return nui.T("Tightest: {0}", ovName(accs[0].a))
		}
		return ""
	}).Get, nil, s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3), s.SingleLine(true), s.MinWidth(0))
}

// ovLine is a window of an account in the widget; left -1: it has none.
type ovLine struct {
	name  string
	left  int
	reset string
}

// ovRow is an account in the widget.
type ovRow struct {
	id, icon, name, plan string
	h5, wk, tight        ovLine
	say                  string // which window is the tightest
}

func ovRows(w *client.Workspace) []ovRow {
	now := time.Now()
	var out []ovRow
	for _, a := range ovAccounts(w, now) {
		out = append(out, ovRow{a.a.ID, a.a.Icon, ovName(a.a), quotaview.PlanName(a.a.Plan), ovLine{nui.T("5 hours"), a.h5, ovReset(a.r5, now)}, ovLine{nui.T("This week"), a.wk, ovReset(a.rw, now)},
			ovLine{a.tightName, a.tightest, ovReset(a.tightReset, now)}, tightLine(a)})
	}
	return out
}

func ovQuotaWidget(p *nui.Page, _ *client.Workspace, ww, hh int) {
	nui.WatchUsage(p)
	rows := nui.PickList(p, ovRows)
	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() { kit.WidgetEmpty(p.Phone, nui.T("No accounts with a quota yet.")) }, func() {
		first := func() []ovRow { return rows.Get()[:min(1, len(rows.Get()))] }
		id := func(r ovRow) string { return r.id }
		switch {
		case ww == 1 && hh == 1:
			ui.For(first, id, func(r ovRow) {
				if p.Phone {
					kit.PhoneStat(fmt.Sprintf("%d%%", r.tight.left), leftColor(r.tight.left), func() string { return r.name }, func() string { return r.say })
					return
				}
				kit.Stat(fmt.Sprintf("%d%%", r.tight.left), leftColor(r.tight.left), func() string { return r.name }, func() string { return r.say })
			})
		case hh == 1:
			ui.For(first, id, func(r ovRow) {
				ovRowButton(p, r).Children(func() {
					kit.Avatar(r.icon, r.name, 20)
					ui.Text(r.name).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(nui.Tok().Text), s.SingleLine(true), s.MaxWidth(120))
					ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() { r.tight.draw(ww) })
				})
			})
		default:
			ovList(p, rows, ww, hh)
		}
	})
}

func leftColor(left int) s.Color {
	if kit.QuotaLevel(left) == nui.ToneError {
		return nui.ToneFG(nui.ToneError)
	}
	return nui.Tok().Text
}

func ovRowButton(p *nui.Page, r ovRow) ui.Element {
	return kit.ListRow().Label(r.name).OnClick(func() { p.Go("/quotas?account=" + r.id) })
}

// draw is a window on a line: its name, bar, percent and, two columns wide
// and up, its reset.
func (l ovLine) draw(ww int) {
	if l.left < 0 {
		return
	}
	// The name's column: "This week" is wider than "本周" (44 cut it to
	// "This w…").
	nameW := float32(44)
	if nui.Lang() != "zh" {
		nameW = 62
	}
	kit.Row().Style(s.Gap(6)).Children(func() {
		ui.Text(l.name).Style(s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text), s.Width(nameW), s.NoShrink(true), s.SingleLine(true))
		kit.QuotaBar(l.left)
		ui.Text(fmt.Sprintf("%d%%", l.left)).Style(s.FontSize(nui.FSXs), s.FontWeight(650), s.TextColor(leftColor(l.left)), s.Width(34), s.NoShrink(true), s.SingleLine(true))
		if ww >= 2 {
			kit.Faint(l.reset).Style(s.NoShrink(true), s.MaxWidth(110))
		}
	})
}

// ovList is each account on three lines; three columns and three rows wide
// and up, the pool's averages on top.
func ovList(p *nui.Page, rows *ui.Memo[[]ovRow], ww, hh int) {
	k := nui.Tok()
	room := float32(hh)*86 + float32(hh-1)*14 - 54
	if ww >= 3 && hh >= 3 {
		room -= 62
		avg := func(label string, of func(ovRow) int) {
			ui.Column().Children(func() {
				kit.Faint(label)
				ui.Text(func() string {
					sum, n := 0, 0
					for _, r := range rows.Get() {
						if v := of(r); v >= 0 {
							sum, n = sum+v, n+1
						}
					}
					if n == 0 {
						return "—"
					}
					return fmt.Sprintf("%d%%", sum/n)
				}).Style(s.FontSize(20), s.FontWeight(700), s.TextColor(k.Text), s.SingleLine(true))
			})
		}
		ui.Row().Style(s.Gap(22), s.Padding(0, 0, 8, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(k.Hairline), s.NoShrink(true)).Children(func() {
			avg(nui.T("5-hour average left"), func(r ovRow) int { return r.h5.left })
			avg(nui.T("Weekly average left"), func(r ovRow) int { return r.wk.left })
		})
	}
	most := max(1, int(room/72))
	ui.For(func() []ovRow { return rows.Get()[:min(most, len(rows.Get()))] }, func(r ovRow) string { return r.id }, func(r ovRow) {
		ovRowButton(p, r).Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(4), s.Padding(4, 6)).Children(func() {
			kit.Row().Children(func() {
				kit.Avatar(r.icon, r.name, 20)
				ui.Text(r.name).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				if ww >= 3 && r.plan != "" {
					kit.Faint(r.plan)
				}
			})
			r.h5.draw(ww)
			r.wk.draw(ww)
		})
	})
	ui.Show(func() bool { return len(rows.Get()) > most }, func() {
		ui.Spacer()
		kit.Faint(func() string { return nui.T("{0} more accounts", len(rows.Get())-most) })
	})
}
