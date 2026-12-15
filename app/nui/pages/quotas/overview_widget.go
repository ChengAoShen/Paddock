package quotas

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The quota widget on the Overview (SPEC §2.1): at 1×1 the tightest
// account's percent left, its name and which window; narrow, each account
// on three lines (name; the 5-hour bar; the weekly bar); three columns
// and three rows wide and up, the pool's averages on top. Drawn as the
// Quotas page's ① is (0.0.22): by vendor, the own login named 本机登录,
// and under each vendor who its next conversation uses.

func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "quota", Name: func() string { return nui.T("Quota") },
		Icon: "data_usage", Color: ui.Hex("#0a66e4"), Page: "/quotas",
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
		o.tightest, o.tightName, o.tightReset = o.wk, nui.T("Week"), o.rw
		if o.h5 >= 0 && (o.wk < 0 || o.h5 <= o.wk) {
			o.tightest, o.tightName, o.tightReset = o.h5, nui.T("5h"), o.r5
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

func ovName(a client.Account) string {
	if a.Own {
		return nui.T("Own login")
	}
	return cmp.Or(a.Label, a.Provider, a.ID)
}

// ovKindRank orders the widget's vendors as the Quotas page's ①: those
// run direct first.
func ovKindRank(kind string) int {
	for i, d := range directKinds {
		if d.kind == kind {
			return i
		}
	}
	return len(directKinds)
}

func ovReset(at, now time.Time) string {
	if at.IsZero() {
		return nui.T("not in use")
	}
	return nui.ResetWhen(at, now, false)
}

func ovQuotaExtra(c *ui.Context, _ *nui.Page, w *client.Workspace, _, _ int) {
	if accs := ovAccounts(w, time.Now()); len(accs) > 0 {
		kit.Faint(c, nui.T("Tightest: {0}", ovName(accs[0].a)))
	}
}

func ovQuotaWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	nui.WatchUsage(c, p.App)
	now := time.Now()
	accs := ovAccounts(w, now)
	k := nui.Tok(c)
	if len(accs) == 0 {
		nui.Note(c, nui.T("No accounts with a quota yet."))
		return
	}
	t := accs[0]
	if ww == 1 && hh == 1 {
		col := k.Text
		if kit.QuotaLevel(t.tightest) == nui.ToneError {
			col = nui.ToneFG(c, nui.ToneError)
		}
		kit.Stat(c, fmt.Sprintf("%d%%", t.tightest), col, ovName(t.a), tightLine(t))
		return
	}
	// The window's name column: "This week" is wider than "本周" (44
	// cut it to "This w…").
	nameW := float32(44)
	if nui.Lang() != "zh" {
		nameW = 62
	}
	line := func(name string, left int, reset time.Time) {
		if left < 0 {
			return
		}
		kit.Row(c).Gap(6).Children(func() {
			ui.Text(c, name).FontSize(nui.FSXs).TextColor(k.Text).Width(nameW).Shrink(0).SingleLine()
			kit.QuotaBar(c, left)
			pc := ui.Text(c, fmt.Sprintf("%d%%", left)).FontSize(nui.FSXs).FontWeight(650).TextColor(k.Text).Width(34).Shrink(0).SingleLine()
			if kit.QuotaLevel(left) == nui.ToneError {
				pc.TextColor(nui.ToneFG(c, nui.ToneError))
			}
			if ww >= 2 {
				kit.Faint(c, ovReset(reset, now)).Shrink(0).MaxWidth(110)
			}
		})
	}
	open := func(a client.Account) { p.Go("/quotas?account=" + a.ID) }
	if hh == 1 {
		row := kit.ListRow(c.Key(t.a.ID)).Label(ovName(t.a))
		if row.Clicked() {
			open(t.a)
		}
		row.Children(func() {
			kit.Avatar(c, t.a.Icon, ovName(t.a), 20)
			ui.Text(c, ovName(t.a)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().MaxWidth(120)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() { line(t.tightName, t.tightest, t.tightReset) })
		})
		return
	}
	pool := ww >= 3 && hh >= 3
	room := float32(hh)*86 + float32(hh-1)*14 - 54
	if pool {
		room -= 62
		avg := func(f func(ovAcc) int) string {
			sum, n := 0, 0
			for _, a := range accs {
				if v := f(a); v >= 0 {
					sum += v
					n++
				}
			}
			if n == 0 {
				return "—"
			}
			return fmt.Sprintf("%d%%", sum/n)
		}
		ui.Row(c).Gap(22).PaddingBottom(8).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Shrink(0).Children(func() {
			for _, s := range [][2]string{{nui.T("5-hour average left"), avg(func(a ovAcc) int { return a.h5 })}, {nui.T("Weekly average left"), avg(func(a ovAcc) int { return a.wk })}} {
				ui.Column(c).Children(func() {
					kit.Faint(c, s[0])
					ui.Text(c, s[1]).FontSize(20).FontWeight(700).TextColor(k.Text).SingleLine()
				})
			}
		})
	}
	capN := max(1, int(room/72))
	list := slices.Clone(accs[:min(capN, len(accs))])
	slices.SortStableFunc(list, func(x, y ovAcc) int { return ovKindRank(x.a.Kind) - ovKindRank(y.a.Kind) })
	kind := ""
	for _, a := range list {
		if a.a.Kind != kind && ww >= 2 && len(list) > 1 {
			kind = a.a.Kind
			name, _ := vendorOf(kind)
			for _, d := range directKinds {
				if d.kind == kind {
					name = d.program
				}
			}
			next := ""
			if pick, ok := client.DirectFor(w, kind); ok {
				if n, ok := pick.NextAccount(); ok {
					next = nui.T("Next: {0}", cmp.Or(map[bool]string{true: nui.T("Own login")}[n.Own], n.Label))
				}
			}
			kit.Row(c.Key("k:" + kind)).Gap(6).Children(func() {
				ui.Text(c, cmp.Or(name, kind)).FontSize(nui.FS2xs).FontWeight(600).TextColor(k.Text3).SingleLine()
				if next != "" {
					ui.Spacer(c)
					kit.Faint(c, next).MaxWidth(160)
				}
			})
		}
		row := kit.ListRow(c.Key(a.a.ID)).Column().AlignItems(ui.Stretch).Gap(4).Padding(4, 6).Label(ovName(a.a))
		if row.Clicked() {
			open(a.a)
		}
		row.Children(func() {
			kit.Row(c).Children(func() {
				kit.Avatar(c, a.a.Icon, ovName(a.a), 20)
				ui.Text(c, ovName(a.a)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if ww >= 3 && a.a.Plan != "" {
					kit.Faint(c, a.a.Plan)
				}
			})
			line(nui.T("5 hours"), a.h5, a.r5)
			line(nui.T("This week"), a.wk, a.rw)
		})
	}
	if rest := len(accs) - capN; rest > 0 {
		ui.Spacer(c)
		kit.Faint(c, nui.T("{0} more accounts", rest))
	}
}
