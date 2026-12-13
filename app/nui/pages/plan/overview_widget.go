package plan

import (
	"net/url"
	"time"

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
		Icon: "calendar_month", Color: ui.Hex("#e5484d"), Page: "/plan",
		Sizes: [][2]int{{1, 1}, {2, 1}, {2, 2}, {4, 2}},
		Count: func(w *client.Workspace) int {
			items, _ := Items(w, nil, time.Now(), Days)
			return len(items)
		},
		Extra: func(c *ui.Context, _ *nui.Page, _ *client.Workspace, _, _ int) { kit.Faint(c, nui.T("Next 7 days")) },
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

func ovPlanWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	now := time.Now()
	var rules []client.AutoRule
	if r := nui.Load(p.App, rulesKey, loadRules); r.Ready && r.Err == nil {
		rules = r.Value
	}
	items, _ := Items(w, rules, now, Days)
	k := nui.Tok(c)
	if len(items) == 0 {
		nui.Note(c, nui.T("Nothing planned yet."))
		return
	}
	if ww == 1 && hh == 1 {
		it := items[0]
		top := it.At.Format("15:04")
		if it.Overdue {
			top = nui.T("Overdue")
		}
		ui.Text(c, top).FontSize(22).FontWeight(700).TextColor(kit.PlanColor(c, it.Kind)).SingleLine()
		kit.Muted(c, it.Title)
		return
	}
	capN := max(1, int((float32(hh)*86+float32(hh-1)*14-54)/36))
	for _, it := range items[:min(capN, len(items))] {
		row := kit.ListRow(c.Key(it.EventID + "|" + it.RuleID + "|" + it.Title + "|" + it.At.String())).Label(it.Title)
		if row.Clicked() {
			p.Go(ovRoute(it))
		}
		row.Children(func() {
			kit.ColorBar(c, kit.PlanColor(c, it.Kind), 26)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, it.Title).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).SingleLine().MinWidth(0)
				s := ovWhen(it, now)
				if it.Source != "" {
					s += " · " + it.Source
				}
				kit.Faint(c, s)
			})
		})
	}
}
