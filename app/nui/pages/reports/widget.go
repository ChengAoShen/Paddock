package reports

import (
	"fmt"
	"net/url"
	"reflect"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The report page on the Overview (SPEC §2, PLAN-0.0.22 二.8): its
// largest widget. In one cell, how many reports wait for an answer;
// wider, the newest reports as short cards (who, the outcome, the first
// line), the ones waiting first.

func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "reports", Name: func() string { return nui.T("Reports") },
		Icon: "task_alt", Color: s.Hex("#34c759"), Page: "/reports",
		Sizes: [][2]int{{4, 3}, {2, 3}, {2, 4}, {2, 2}, {4, 4}, {6, 4}, {1, 1}},
		Draw:  func(p *nui.Page, _ *client.Workspace, w, h int) { widget(p, w, h) },
	})
}

// widgetRows is how many reports w×h cells hold, less the card's head and
// padding: one at least.
func widgetRows(h int) int {
	const row, gap = 58, 6
	body := h*86 + (h-1)*14 - 54
	return max(1, (body+gap)/(row+gap))
}

func widget(p *nui.Page, w, h int) {
	k := nui.Tok()
	all := kit.Reports(p)
	open := func() int {
		n := 0
		for _, r := range all.Get().List {
			if r.Open() {
				n++
			}
		}
		return n
	}
	shown := ui.NewMemoFunc(func() []client.Report {
		var waiting, unread []client.Report
		for _, r := range all.Get().List {
			if r.Open() {
				waiting = append(waiting, r)
			} else if p.App.ReportUnread(r) {
				unread = append(unread, r) // read ones are on the page
			}
		}
		l := slices.Concat(waiting, unread)
		return l[:min(len(l), widgetRows(h))]
	}, func(x, y []client.Report) bool { return reflect.DeepEqual(x, y) })
	ui.Show(func() bool { return !all.Get().Read }, func() { nui.Loading() }, func() {
		if w == 1 && h == 1 {
			kit.Stat(func() string { return fmt.Sprint(open()) }, func() s.Color {
				if open() > 0 {
					return k.Green
				}
				return s.Color{}
			}, func() string { return nui.T("Needs you") })
			return
		}
		ui.Show(func() bool { return len(shown.Get()) == 0 }, func() {
			kit.WidgetEmpty(p.Phone, func() string {
				if len(all.Get().List) == 0 {
					return nui.T("No reports yet")
				}
				return nui.T("No new reports")
			})
		}, func() {
			ui.Column().Style(s.Gap(6), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
				ui.For(shown, func(r client.Report) string { return r.ID }, func(r client.Report) { widgetRow(p, r, w >= 3) })
			})
		})
	})
}

// rowLine is the line under a report's title in a row.
func rowLine(r client.Report) (string, bool) {
	_, text, todo := rowText(entry{report: &r})
	return text, todo
}

func widgetRow(p *nui.Page, r client.Report, wide bool) {
	kit.ListRow().Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Gap(4), s.Padding(7, 10)).Label(r.Title()).Children(func() {
		kit.Row().Children(func() {
			kit.Avatar(r.Icon, r.Agent, 18)
			unreadMark(p, r, 7)
			ui.Text(r.Title()).Style(name, s.FontWeight(600), s.Shrink(1), s.MinWidth(0))
			ui.Spacer()
			if wide {
				kit.Faint(nui.Pick(p, func(w *client.Workspace) string { _, name := projectOf(w, r); return name })).Style(s.NoShrink(true), s.MaxWidth(120), s.SingleLine(true))
			}
			outcomePill(r)
		})
		if text, todo := rowLine(r); text != "" {
			t := kit.Muted(text)
			if todo {
				t.Style(s.TextColor(nui.Tok().OrangeFG))
			}
		}
	}).OnClick(func() {
		p.App.ReportRead(r)
		stateOf(p.App).sel.Set("r-" + r.ID)
		if p.Phone {
			p.Go("/reports/" + url.PathEscape("r-"+r.ID))
			return
		}
		p.Go("/reports")
	})
}
