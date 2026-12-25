package plan

import (
	"cmp"
	"fmt"
	"reflect"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// dayRow is a day of the calendar with what is on it, or (label) the days
// with nothing, one line for several in a row.
type dayRow struct {
	label string
	today bool
	name  string // "Today · Sunday"
	date  string // "12/24"
	items []Item
}

// week is the calendar as it shows: its rows and how many deadlines come
// after the last day.
type week struct {
	rows  []dayRow
	later string
}

func weekOf(w *client.Workspace, rules []client.AutoRule, now time.Time) week {
	items, later := Items(w, rules, now, Days)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	date := func(d time.Time) string { return fmt.Sprintf("%d/%d", int(d.Month()), d.Day()) }
	var out week
	first, last := -1, -1 // the days with nothing going on now
	flush := func() {
		if first < 0 {
			return
		}
		a, b := dayLabel(today.AddDate(0, 0, first), today), dayLabel(today.AddDate(0, 0, last), today)
		label := nui.T("{0}: nothing planned", a)
		if last > first {
			label = nui.T("{0} – {1}: nothing planned", a, b)
		}
		out.rows = append(out.rows, dayRow{label: label})
		first = -1
	}
	for d := range Days {
		from, to := today.AddDate(0, 0, d), today.AddDate(0, 0, d+1)
		row := dayRow{today: d == 0, name: dayLabel(from, today), date: date(from)}
		for _, it := range items {
			if !it.At.Before(from) && it.At.Before(to) {
				row.items = append(row.items, it)
			}
		}
		if len(row.items) == 0 && d > 0 {
			if first < 0 {
				first = d
			}
			last = d
			continue
		}
		flush()
		out.rows = append(out.rows, row)
	}
	flush()
	if later > 0 {
		out.later = nui.T("{0} more deadline(s) after {1}", later, date(today.AddDate(0, 0, Days-1)))
	}
	return out
}

// calendar is today and the next 7 days; days with nothing fold into one
// line, as do several in a row.
func (p *page) calendar() {
	k := nui.Tok()
	wk := ui.NewMemoFunc(func() week { return weekOf(p.Workspace(), loaded(p.rules), time.Now()) },
		func(a, b week) bool { return reflect.DeepEqual(a, b) })
	rows := func() []dayRow { return wk.Get().rows }
	key := func(r dayRow) string { return fmt.Sprintf("%+v", r) } // a day is made again as what is on it changes
	later := func() {
		nui.ShownLine(func() string { return wk.Get().later }, nil, s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.Padding(4))
	}
	if p.Phone {
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.For(rows, key, p.phoneDay)
			later()
		})
		return
	}
	ui.Column().Style(s.Gap(nui.PageGap)).Children(func() {
		kit.Card().Style(s.Padding(0), s.Gap(0)).Children(func() {
			ui.Column().Dividers(s.Rule{Width: 1, Color: k.Hairline}).Children(func() { ui.For(rows, key, p.deskDay) })
		})
		later()
	})
}

func (p *page) phoneDay(r dayRow) {
	k := nui.Tok()
	if r.label != "" {
		ui.Text(r.label).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.Padding(8, 4, 0, 4))
		return
	}
	col := k.Text3
	if r.today {
		col = k.Accent
	}
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(r.name+" · "+r.date).Style(s.FontSize(nui.FSXs), s.FontWeight(600), s.TextColor(col), s.Padding(10, 4, 2, 4))
		kit.Card().Style(s.Padding(4, 14), s.Gap(0)).Children(func() {
			if len(r.items) == 0 {
				ui.Text(nui.T("Nothing planned")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.Padding(10, 0))
			}
			ui.Column().Dividers(s.Rule{Width: 1, Color: k.Hairline}).Children(func() {
				for _, it := range r.items {
					phoneItem(it).OnClick(func() { p.open(it) })
				}
			})
		})
	})
}

func (p *page) deskDay(r dayRow) {
	k := nui.Tok()
	if r.label != "" {
		ui.Text(r.label).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.Padding(9, 16))
		return
	}
	// "Today · Sunday" took two lines in 92 (English day names are longer
	// than 周日).
	dayW := float32(92)
	if nui.Lang() != "zh" {
		dayW = 150
	}
	col := k.Text
	if r.today {
		col = k.Accent
	}
	ui.Row().Style(s.Gap(18), s.Padding(14, 16), s.Align(s.Start)).Children(func() {
		ui.Column().Style(s.Width(dayW), s.NoShrink(true), s.Gap(2)).Children(func() {
			ui.Text(r.name).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(col))
			nui.Faint(r.date)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
			if len(r.items) == 0 {
				ui.Text(nui.T("Nothing planned")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.Padding(6, 0))
			}
			for _, it := range r.items {
				deskItem(it).OnClick(func() { p.open(it) })
			}
		})
	})
}

// open opens an item of the calendar in the drawer.
func (p *page) open(it Item) {
	switch {
	case it.EventID != "":
		p.openEvent(it.EventID)
	case it.RuleID != "":
		for _, r := range loaded(p.rules) {
			if r.ID == it.RuleID {
				p.openRule(r)
			}
		}
	case len(it.Resets) > 0:
		p.openResets(it)
	}
}

// itemTime is an item's time on its row: an overdue one says so.
func itemTime(it Item) (string, s.Color) {
	if it.Overdue {
		return nui.T("Overdue"), nui.Tok().RedFG
	}
	return it.At.Local().Format("15:04"), nui.Tok().Text
}

// deskItem is an item on the desktop (.ev): its bar, time, title and
// source, the kind's chip.
func deskItem(it Item) ui.Element {
	k := nui.Tok()
	at, col := itemTime(it)
	return kit.CardButton().Style(s.Direction(s.Horizontal), s.Padding(8, 10), s.Gap(10), s.Align(s.Center)).Label(at + " " + it.Title).Children(func() {
		kit.PlanBar(it.Kind)
		ui.Text(at).Style(s.FontWeight(600), s.FontSize(nui.FSSm), s.TextColor(col), s.Width(52), s.NoShrink(true), s.SingleLine(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(it.Title).Style(s.FontSize(nui.FSSm), s.FontWeight(550), s.TextColor(k.Text), s.SingleLine(true))
			if it.Source != "" {
				ui.Text(it.Source).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true))
			}
		})
		kit.Chip(kindName(it.Kind))
	})
}

// phoneItem is an item on a phone: two lines (time and title, then its
// source), its bar, no chip.
func phoneItem(it Item) ui.Element {
	k := nui.Tok()
	at, col := itemTime(it)
	return ui.ButtonBase().Style(s.Direction(s.Horizontal), s.Padding(11, 0), s.Gap(10), s.Align(s.Stretch), s.Justify(s.Start), s.MinHeight(44)).Label(at + " " + it.Title).Children(func() {
		kit.PlanBar(it.Kind)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Text(at).Style(s.FontWeight(700), s.FontSize(nui.FSSm), s.TextColor(col), s.NoShrink(true))
				ui.Text(it.Title).Style(s.FontSize(nui.FSSm), s.FontWeight(550), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			})
			ui.Text(cmp.Or(it.Source, kindName(it.Kind))).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true))
		})
	})
}
