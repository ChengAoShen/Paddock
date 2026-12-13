package schedule

import (
	"cmp"
	"net/url"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The plan widget on the Overview (SPEC §2.1): at 1×1 the next thing's
// time and title; wider, the next seven days, a line each: its color bar
// (blue a scheduled run, red a deadline, purple an event), its title, its
// day and time and where it comes from. A line opens that item.

func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "plan", Name: func() string { return nui.T("Plan") },
		Icon: "calendar_month", Color: ui.Hex("#e5484d"), Page: "/schedule",
		Sizes: [][2]int{{1, 1}, {2, 1}, {2, 2}, {4, 2}},
		Count: func(w *client.Workspace) int { return len(ovPlans(w, time.Now())) },
		Extra: func(c *ui.Context, _ *nui.Page, _ *client.Workspace, _, _ int) { kit.Faint(c, nui.T("Next 7 days")) },
		Draw:  ovPlanWidget,
	})
}

// ovPlan is a planned thing: an event, or a rule's next run.
type ovPlan struct {
	id, title, sub, route string
	at                    time.Time
	deadline, rule        bool
}

// ovPlans are what is planned from now to seven days on, soonest first.
func ovPlans(w *client.Workspace, now time.Time) []ovPlan {
	end := now.AddDate(0, 0, 7)
	var out []ovPlan
	for _, e := range w.Events {
		at := cmp.Or(e.PlannedStart, e.DeadlineAt)
		if e.Status == "done" || e.Status == "completed" || at.IsZero() || at.Before(now.Add(-time.Hour)) || at.After(end) {
			continue
		}
		out = append(out, ovPlan{id: e.ID, title: e.Title, route: "/schedule?event=" + url.QueryEscape(e.ID), at: at,
			deadline: !e.DeadlineAt.IsZero() && e.PlannedStart.IsZero(), sub: ovProject(w, e.ProjectID)})
	}
	for _, r := range w.Workflows {
		if r.Disabled || r.Paused || r.NextRun.IsZero() || r.NextRun.After(end) {
			continue
		}
		out = append(out, ovPlan{id: r.ID, title: r.Title, route: "/rules", at: r.NextRun, rule: true, sub: nui.T("Rule")})
	}
	slices.SortStableFunc(out, func(a, b ovPlan) int { return a.at.Compare(b.at) })
	return out
}

func ovProject(w *client.Workspace, id string) string {
	for _, p := range w.Projects {
		if p.ID == id {
			return cmp.Or(p.Name, p.ID)
		}
	}
	return ""
}

// ovWhen is "Today 18:00", "Tomorrow 09:00", or the weekday.
func ovWhen(at, now time.Time) string {
	y, m, d := now.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	clock := at.Format("15:04")
	switch days := int(at.Sub(day).Hours() / 24); {
	case at.Before(day.AddDate(0, 0, 1)):
		return nui.T("Today") + " " + clock
	case days == 1:
		return nui.T("Tomorrow") + " " + clock
	}
	return nui.T(at.Weekday().String()) + " " + clock
}

func ovPlanWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	now := time.Now()
	items := ovPlans(w, now)
	k := nui.Tok(c)
	if len(items) == 0 {
		nui.Note(c, nui.T("Nothing planned yet."))
		return
	}
	if ww == 1 && hh == 1 {
		ui.Text(c, items[0].at.Format("15:04")).FontSize(22).FontWeight(700).TextColor(k.Text).SingleLine()
		kit.Muted(c, items[0].title)
		return
	}
	capN := max(1, int((float32(hh)*86+float32(hh-1)*14-54)/36))
	for _, it := range items[:min(capN, len(items))] {
		col := ui.Hex("#af52de")
		switch {
		case it.rule:
			col = k.Accent
		case it.deadline:
			col = k.Red
		}
		row := kit.ListRow(c.Key(it.id)).Label(it.title)
		if row.Clicked() {
			p.Go(it.route)
		}
		row.Children(func() {
			kit.ColorBar(c, col, 26)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, it.title).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).SingleLine().MinWidth(0)
				s := ovWhen(it.at, now)
				if it.sub != "" {
					s += " · " + it.sub
				}
				kit.Faint(c, s)
			})
		})
	}
}
