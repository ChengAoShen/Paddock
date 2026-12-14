package plan

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// Days is how many days the calendar shows: today and the next 7.
const Days = 8

// Item is one thing on the calendar: when, what, where it comes from,
// and what opens it.
type Item struct {
	At     time.Time
	Kind   kit.PlanKind
	Title  string
	Source string // the line under the title ("" none)
	// What it is: an event's id (EventID), a rule's (RuleID), or the
	// accounts a quota reset is of (Accounts).
	EventID, RuleID string
	Accounts        []string
	Overdue         bool // an unfinished event whose deadline passed
}

// Items are what the calendar shows from now on, by time, in the days
// [today, today+days): the events' deadlines (an unfinished one whose
// deadline passed is put at the start of today), the planned start of
// work not started yet, quota windows resetting (accounts resetting at
// the same time make one item) and the rules' next runs (a rule an event
// has is the event's). later counts the deadlines after the last day.
// The overview's 计划 widget reads the same list.
func Items(w *client.Workspace, rules []client.AutoRule, now time.Time, days int) (items []Item, later int) {
	now = now.Local()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	to := from.AddDate(0, 0, days)
	in := func(t time.Time) bool { return !t.IsZero() && !t.Before(from) && t.Before(to) }
	project := func(id string) string {
		for _, p := range w.Projects {
			if p.ID == id {
				return cmp.Or(p.Name, p.ID)
			}
		}
		return id
	}
	ruleOfEvent := map[string]bool{}
	for _, e := range w.Events {
		if e.RuleID != "" {
			ruleOfEvent[e.RuleID] = true
		}
		open := e.Status != "done"
		// An event for an agent that is there says which (red when gone).
		who := func(src string) string {
			if e.SessionID == "" {
				return src
			}
			name, _, gone := targetName(w, e.SessionID)
			if gone {
				name = nui.T("The target agent no longer exists")
			}
			return strings.Trim(src+" · → "+name, " ·")
		}
		switch {
		case in(e.DeadlineAt):
			items = append(items, Item{At: e.DeadlineAt, Kind: kit.PlanDeadline, Title: nui.T("Due: {0}", e.Title), Source: who(project(e.ProjectID)), EventID: e.ID})
		case open && !e.DeadlineAt.IsZero() && e.DeadlineAt.Before(from):
			items = append(items, Item{At: from, Kind: kit.PlanDeadline, Title: nui.T("Due: {0}", e.Title),
				Source: nui.T("Overdue since {0}", nui.RunTime(e.DeadlineAt, true)), EventID: e.ID, Overdue: true})
		case open && !e.DeadlineAt.IsZero():
			later++
		}
		if e.Status == "pending" && in(e.PlannedStart) && e.PlannedStart.After(now) {
			src := project(e.ProjectID)
			if e.StartPolicy == "when_quota" {
				src = strings.Trim(src+" · "+nui.T("when quota is there"), " ·")
			}
			items = append(items, Item{At: e.PlannedStart, Kind: kit.PlanScheduled, Title: nui.T("Start: {0}", e.Title), Source: who(src), EventID: e.ID})
		}
	}
	names := map[string]bool{}
	for _, r := range rules {
		names[r.Name] = true
		if r.Disabled || r.Ended != "" || ruleOfEvent[r.ID] || !in(r.NextRun) || r.NextRun.Before(now) {
			continue
		}
		kind := kit.PlanEvent
		if r.When.Kind == client.WhenSchedule || r.When.Kind == client.WhenDeadline {
			kind = kit.PlanScheduled
		}
		items = append(items, Item{At: r.NextRun, Kind: kind, Title: nui.T(cmp.Or(r.Name, WhatText(r.What))),
			Source: nui.T("Rule · {0}", WhereText(w, r.Where)), RuleID: r.ID})
	}
	// Schedules the Hub keeps apart from the rules (loops, pipelines),
	// those not a rule's too.
	for _, f := range w.Workflows {
		if f.Disabled || f.Paused || names[f.Title] || !in(f.NextRun) || f.NextRun.Before(now) {
			continue
		}
		items = append(items, Item{At: f.NextRun, Kind: kit.PlanScheduled, Title: nui.T(f.Title), Source: nui.T("Scheduled")})
	}
	// Quota resets: accounts resetting the same minute are one item.
	type reset struct {
		at   time.Time
		kind string
	}
	var order []reset
	by := map[reset][]string{}
	for _, a := range w.Accounts {
		for _, q := range a.Windows {
			if q.Kind == "balance" || !in(q.ResetAt) || !q.ResetAt.After(now) {
				continue
			}
			k := reset{q.ResetAt.Truncate(time.Minute), q.Kind}
			if _, ok := by[k]; !ok {
				order = append(order, k)
			}
			by[k] = append(by[k], cmp.Or(a.Label, a.ID))
		}
	}
	waiting := 0
	for _, e := range w.Events {
		if e.Status == "pending" && e.StartPolicy == "when_quota" {
			waiting++
		}
	}
	for _, k := range order {
		accts := by[k]
		who := accts[0]
		if len(accts) > 1 {
			who = nui.T("{0} and {1} more", accts[0], len(accts)-1)
		}
		src := ""
		if waiting > 0 {
			src = nui.T("{0} waiting to start", waiting)
		}
		items = append(items, Item{At: k.at, Kind: kit.PlanQuota, Title: nui.T("{0}: {1} quota resets", who, windowName(k.kind)), Source: src, Accounts: accts})
	}
	slices.SortStableFunc(items, func(a, b Item) int {
		if a.Overdue != b.Overdue {
			if a.Overdue {
				return -1
			}
			return 1
		}
		return a.At.Compare(b.At)
	})
	return items, later
}

// windowName is a quota window's kind in words.
func windowName(kind string) string {
	switch kind {
	case "5h":
		return nui.T("5-hour")
	case "day":
		return nui.T("daily")
	case "week":
		return nui.T("weekly")
	case "month":
		return nui.T("monthly")
	}
	return kind
}

// kindName is an item's kind on its chip (the desktop's).
func kindName(k kit.PlanKind) string {
	switch k {
	case kit.PlanDeadline:
		return nui.T("Deadline")
	case kit.PlanQuota:
		return nui.T("Quota")
	case kit.PlanEvent:
		return nui.T("Event")
	}
	return nui.T("Scheduled")
}

// dayName is a day's name on the calendar: 今天 · 周六, 明天 · 周日, 周一…
func dayLabel(day, today time.Time) string {
	wd := weekday(day)
	switch int(day.Sub(today).Hours()+12) / 24 {
	case 0:
		return nui.T("Today · {0}", wd)
	case 1:
		return nui.T("Tomorrow · {0}", wd)
	}
	return wd
}

// weekday is a day's name: 周一, Monday.
func weekday(d time.Time) string {
	if nui.Lang() == "zh" {
		return [7]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[d.Weekday()]
	}
	return d.Weekday().String()
}

// calendar is today and the next 7 days; days with nothing fold into one
// line, as do several in a row.
func calendar(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, rules []client.AutoRule) {
	k := nui.Tok(c)
	now := time.Now()
	items, later := Items(w, rules, now, Days)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	byDay := make([][]Item, Days)
	for _, it := range items {
		d := int(it.At.Local().Sub(today).Hours()) / 24
		if d >= 0 && d < Days {
			byDay[d] = append(byDay[d], it)
		}
	}
	var empty []int
	date := func(d time.Time) string { return fmt.Sprintf("%d/%d", int(d.Month()), d.Day()) }
	flush := func(out func(label string)) {
		if len(empty) == 0 {
			return
		}
		first, last := today.AddDate(0, 0, empty[0]), today.AddDate(0, 0, empty[len(empty)-1])
		label := nui.T("{0}: nothing planned", dayLabel(first, today))
		if len(empty) > 1 {
			label = nui.T("{0} – {1}: nothing planned", dayLabel(first, today), dayLabel(last, today))
		}
		out(label)
		empty = nil
	}
	open := func(it Item) {
		switch {
		case it.EventID != "":
			if i := eventIndex(w, it.EventID); i >= 0 {
				st.dr = eventDrawer(w.Events[i])
			}
		case it.RuleID != "":
			for _, r := range rules {
				if r.ID == it.RuleID {
					st.dr = ruleDrawer(w, r)
				}
			}
		case len(it.Accounts) > 0:
			st.dr = quotaDrawer(it)
		}
	}
	laterLine := func() {
		if later > 0 {
			nui.Faint(c, nui.T("{0} more deadline(s) after {1}", later, date(today.AddDate(0, 0, Days-1)))).Padding(4, 4)
		}
	}
	if p.Phone {
		ui.Column(c).Gap(6).Children(func() {
			emptyLine := func(label string) {
				ui.Text(c, label).FontSize(nui.FSXs).TextColor(k.Text3).Padding(8, 4, 0, 4)
			}
			for d := range Days {
				if len(byDay[d]) == 0 && d > 0 {
					empty = append(empty, d)
					continue
				}
				flush(emptyLine)
				day := today.AddDate(0, 0, d)
				sub := ui.Text(c, dayLabel(day, today)+" · "+date(day)).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text3).Padding(10, 4, 2, 4)
				if d == 0 {
					sub.TextColor(k.Accent)
				}
				kit.Card(c.Key(fmt.Sprint("day", d))).Padding(4, 14).Gap(0).Children(func() {
					if len(byDay[d]) == 0 {
						ui.Text(c, nui.T("Nothing planned")).FontSize(nui.FSSm).TextColor(k.Text3).Padding(10, 0)
					}
					ui.Column(c).Dividers(1, k.Hairline).Children(func() {
						for i, it := range byDay[d] {
							if phoneItem(c.Key(fmt.Sprint(d, ":", i)), it) {
								open(it)
							}
						}
					})
				})
			}
			flush(emptyLine)
			laterLine()
		})
		return
	}
	kit.Card(c).Padding(0).Gap(0).Children(func() {
		ui.Column(c).Dividers(1, k.Hairline).Children(func() {
			emptyLine := func(label string) {
				ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text3).Padding(9, 16)
			}
			for d := range Days {
				if len(byDay[d]) == 0 && d > 0 {
					empty = append(empty, d)
					continue
				}
				flush(emptyLine)
				day := today.AddDate(0, 0, d)
				// "Today · Sunday" took two lines in 92 (English day names
				// are longer than 周日).
				dayW := float32(92)
				if nui.Lang() != "zh" {
					dayW = 150
				}
				ui.Row(c.Key(fmt.Sprint("day", d))).Gap(18).Padding(14, 16).AlignItems(ui.Start).Children(func() {
					ui.Column(c).Width(dayW).Shrink(0).Gap(2).Children(func() {
						t := ui.Text(c, dayLabel(day, today)).FontSize(15).Bold().TextColor(k.Text)
						if d == 0 {
							t.TextColor(k.Accent)
						}
						nui.Faint(c, date(day))
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
						if len(byDay[d]) == 0 {
							ui.Text(c, nui.T("Nothing planned")).FontSize(nui.FSSm).TextColor(k.Text3).Padding(6, 0)
						}
						for i, it := range byDay[d] {
							if deskItem(c.Key(fmt.Sprint(d, ":", i)), it) {
								open(it)
							}
						}
					})
				})
			}
			flush(emptyLine)
		})
	})
	laterLine()
}

// itemTime is an item's time on its row: an overdue one says so.
func itemTime(it Item) string {
	if it.Overdue {
		return nui.T("Overdue")
	}
	return it.At.Local().Format("15:04")
}

// deskItem is an item on the desktop (.ev): its bar, time, title and
// source, the kind's chip; it reports a click.
func deskItem(c *ui.Context, it Item) bool {
	k := nui.Tok(c)
	b := kit.CardButton(c).Row().Padding(8, 10).Gap(10).AlignItems(ui.Center).Label(itemTime(it) + " " + it.Title)
	b.Children(func() {
		kit.PlanBar(c, it.Kind)
		t := ui.Text(c, itemTime(it)).FontWeight(600).FontSize(nui.FSSm).TextColor(k.Text).Width(52).Shrink(0).SingleLine()
		if it.Overdue {
			t.TextColor(k.RedFG)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, it.Title).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).SingleLine()
			if it.Source != "" {
				ui.Text(c, it.Source).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
			}
		})
		kit.Chip(c, kindName(it.Kind))
	})
	return b.Clicked()
}

// phoneItem is an item on a phone: two lines (time and title, then its
// source), its bar, no chip; it reports a tap.
func phoneItem(c *ui.Context, it Item) bool {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Row().Padding(11, 0).Gap(10).AlignItems(ui.Stretch).Justify(ui.Start).MinHeight(44).Label(itemTime(it) + " " + it.Title)
	b.Children(func() {
		kit.PlanBar(c, it.Kind)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				t := ui.Text(c, itemTime(it)).FontWeight(700).FontSize(nui.FSSm).TextColor(k.Text).Shrink(0)
				if it.Overdue {
					t.TextColor(k.RedFG)
				}
				ui.Text(c, it.Title).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
			})
			ui.Text(c, cmp.Or(it.Source, kindName(it.Kind))).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
		})
	})
	return b.Clicked()
}
