package plan

import (
	"fmt"
	"net/url"
	"reflect"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The plan widget on the Overview (SPEC §2.1), reading the calendar's own
// list (Items): at 1×1 the next thing's time and title; wider, the next
// seven days, a line each: its color bar (PlanColor), its title, its day
// and time and where it comes from. A line opens that item on the plan.

func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "plan", Name: func() string { return nui.T("Plan") },
		Icon: "calendar_month", Color: s.Hex("#e5484d"), Page: "/plan",
		Sizes: [][2]int{{1, 1}, {2, 1}, {2, 2}, {4, 2}},
		Count: func(w *client.Workspace) int {
			items, _ := Items(w, nil, time.Now(), Days)
			return len(items)
		},
		Extra: func(_ *nui.Page, _ *client.Workspace, _, _ int) { kit.Faint(nui.T("Next 7 days")) },
		Draw:  ovPlanWidget,
	})
}

// ovRoute is where a click on an item goes: an event to its drawer, a
// rule to the rules tab, a quota reset to the quotas.
func ovRoute(it Item) string {
	switch {
	case it.EventID != "":
		return "/plan?event=" + url.QueryEscape(it.EventID)
	case it.RuleID != "":
		return "/plan?tab=" + url.QueryEscape(tabRules)
	case it.Kind == kit.PlanQuota:
		return "/quotas"
	}
	return "/plan"
}

// ovWhen is "Today 18:00", "Tomorrow 09:00", or the weekday's.
func ovWhen(it Item, now time.Time) string {
	if it.Overdue {
		return nui.T("Overdue")
	}
	at := it.At.In(now.Location())
	day := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, now.Location())
	}
	clock := at.Format("15:04")
	switch int(day(at).Sub(day(now)).Hours()+12) / 24 {
	case 0:
		return nui.T("Today") + " " + clock
	case 1:
		return nui.T("Tomorrow") + " " + clock
	}
	return weekday(at) + " " + clock
}

// ovItem is an item with when it is, as the widget says it.
type ovItem struct {
	Item
	when string
}

func ovPlanWidget(p *nui.Page, _ *client.Workspace, ww, hh int) {
	k := nui.Tok()
	rules := nui.Load(p, rulesKey, loadRules)
	n := max(1, int(kit.BodyH(hh)/36))
	if p.Phone {
		n = kit.PhoneRows(hh, nui.PhoneTap)
	}
	items := ui.NewMemoFunc(func() []ovItem {
		w, now := p.Workspace(), time.Now()
		if w == nil {
			return nil
		}
		list, _ := Items(w, loaded(rules), now, Days)
		var out []ovItem
		for _, it := range list[:min(n, len(list))] {
			out = append(out, ovItem{it, ovWhen(it, now)})
		}
		return out
	}, func(a, b []ovItem) bool { return reflect.DeepEqual(a, b) })
	ui.Show(func() bool { return len(items.Get()) == 0 }, func() { kit.WidgetEmpty(p.Phone, nui.T("Nothing planned yet.")) }, func() {
		if ww == 1 && hh == 1 {
			first := func() ovItem {
				if l := items.Get(); len(l) > 0 {
					return l[0]
				}
				return ovItem{}
			}
			kit.Stat(func() string { at, _ := itemTime(first().Item); return at }, func() s.Color { return kit.PlanColor(first().Kind) },
				func() string { return first().Title }, func() string { return first().when })
			return
		}
		if p.Phone {
			ui.Column().Style(s.Margin(0, -14), s.MinWidth(0), s.Grow(1)).Dividers(s.Rule{Width: 1, Color: k.Hairline}).Children(func() {
				ui.For(items, func(it ovItem) string { return fmt.Sprintf("%+v", it) }, func(it ovItem) {
					kit.PhoneRow(it.Title).Style(s.Grow(1), s.MaxHeight(52)).OnClick(func() { p.Go(ovRoute(it.Item)) }).Children(func() {
						ui.Row().Style(s.Height(20)).Children(func() { kit.PlanBar(it.Kind) })
						kit.PhoneText(it.Title, 14, k.Text).Style(s.Grow(1), s.Basis(0))
						kit.PhoneLine(it.when).Style(s.NoShrink(true))
					})
				})
			})
			return
		}
		ui.For(items, func(it ovItem) string { return fmt.Sprintf("%+v", it) }, func(it ovItem) {
			kit.ListRow().Label(it.Title).OnClick(func() { p.Go(ovRoute(it.Item)) }).Children(func() {
				kit.ColorBar(kit.PlanColor(it.Kind), 26)
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(it.Title).Style(s.FontSize(nui.FSSm), s.FontWeight(550), s.TextColor(k.Text), s.SingleLine(true), s.MinWidth(0))
					line := it.when
					if it.Source != "" {
						line += " · " + it.Source
					}
					kit.Faint(line)
				})
			})
		})
	})
}
