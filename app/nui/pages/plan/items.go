package plan

import (
	"cmp"
	"slices"
	"strings"
	"time"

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
	// quota windows that reset that day (Resets).
	EventID, RuleID string
	Resets          []Reset
	Overdue         bool // an unfinished event whose deadline passed
}

// Reset is a quota window resetting: the accounts whose window resets then.
type Reset struct {
	At       time.Time
	Title    string
	Accounts []string
}

// Items are what the calendar shows from now on, by time, in the days
// [today, today+days): the events' deadlines (an unfinished one whose
// deadline passed is put at the start of today), the planned start of
// work not started yet, quota windows resetting (a day's are one item) and the rules' next runs (a rule an event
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
	items = append(items, resets(w, now, in)...)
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

// resets are the quota windows resetting while in, a line a day: the
// accounts resetting the same minute are one reset, and a day with several
// says how many, from the first one's time.
func resets(w *client.Workspace, now time.Time, in func(time.Time) bool) []Item {
	type key struct {
		at   time.Time
		kind string
	}
	var order []key
	by := map[key][]string{}
	names := map[key]string{}
	for _, a := range w.Accounts {
		for _, q := range a.Windows {
			if q.Kind == "balance" || !in(q.ResetAt) || !q.ResetAt.After(now) {
				continue
			}
			k := key{q.ResetAt.Local().Truncate(time.Minute), q.Kind}
			if _, ok := by[k]; !ok {
				order = append(order, k)
				names[k] = nui.QuotaWindowName(client.QuotaWindow{Kind: q.Kind})
			}
			by[k] = append(by[k], cmp.Or(a.Label, a.ID))
		}
	}
	slices.SortStableFunc(order, func(a, b key) int { return a.at.Compare(b.at) })
	waiting := 0
	for _, e := range w.Events {
		if e.Status == "pending" && e.StartPolicy == "when_quota" {
			waiting++
		}
	}
	var out []Item
	for _, k := range order {
		who := by[k][0]
		if n := len(by[k]); n > 1 {
			who = nui.T("{0} and {1} more", who, n-1)
		}
		r := Reset{k.at, nui.T("{0}: quota resets ({1})", who, names[k]), by[k]}
		if n := len(out); n > 0 && out[n-1].At.YearDay() == k.at.YearDay() {
			out[n-1].Resets = append(out[n-1].Resets, r)
			continue
		}
		out = append(out, Item{At: k.at, Kind: kit.PlanQuota, Resets: []Reset{r}})
	}
	for i := range out {
		it := &out[i]
		var src []string
		it.Title = it.Resets[0].Title
		if n := len(it.Resets); n > 1 {
			it.Title = nui.T("{0} quota resets", n)
			var who []string
			for _, r := range it.Resets {
				for _, a := range r.Accounts {
					if !slices.Contains(who, a) {
						who = append(who, a)
					}
				}
			}
			src = append(src, strings.Join(who, listSep()))
		}
		if waiting > 0 {
			src = append(src, nui.T("{0} waiting to start", waiting))
		}
		it.Source = strings.Join(src, " · ")
	}
	return out
}

// listSep is what stands between names in a line.
func listSep() string {
	if nui.Lang() == "zh" {
		return "、"
	}
	return ", "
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

// dayLabel is a day's name on the calendar: 今天 · 周六, 明天 · 周日, 周一…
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
func weekday(d time.Time) string { return nui.T(d.Weekday().String()) }
