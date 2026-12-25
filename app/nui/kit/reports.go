package kit

import (
	"context"
	"fmt"
	"hash/fnv"
	"reflect"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The agents' reports (汇报) as every place that shows or counts them reads
// them: the report page, its widget, the phone's Me.

// reportsKey names the list to load: it changes when a report may have come or
// changed (an agent's report, a message on the bus) and every two
// minutes, so a workspace change alone does not read it again.
func reportsKey(w *client.Workspace) string {
	h := fnv.New64a()
	for _, a := range w.Agents {
		if a.ReportStatus != "" {
			fmt.Fprintf(h, "%s|%s|%s\n", a.ID, a.ReportStatus, a.ReportSummary)
		}
	}
	for _, a := range w.Agents {
		// A turn's end may keep the agent's reply as its report.
		if client.Matters(w, a) {
			fmt.Fprintf(h, "%s|%d|%s\n", a.ID, a.Turns, a.Status)
		}
	}
	n := 0
	for _, m := range w.Messages {
		if m.Kind == "report" {
			n++
		}
	}
	return fmt.Sprintf("%sreports:%x:%d:%d", nui.KeepPrefix, h.Sum64(), n, time.Now().Unix()/120)
}

// ReportList is the reports, newest first: the last list read while a
// newer one loads, and whether one was read.
type ReportList struct {
	List []client.Report
	Read bool
}

// Reports follows the person's reports.
func Reports(p *nui.Page) *ui.Memo[ReportList] { return reportsOf(p.App, p) }

func reportsOf(a *nui.App, p nui.Source) *ui.Memo[ReportList] {
	last := nui.StateOf(a, "kit.reports", func() *ReportList { return &ReportList{} })
	d := nui.LoadLatest(p, func() (string, nui.Fetch[[]client.Report]) {
		w := p.Workspace()
		if w == nil {
			return "", nil
		}
		return reportsKey(w), func(ctx context.Context, src client.Source) ([]client.Report, error) {
			r, ok := src.(client.ReportsAPI)
			if !ok {
				return nil, client.ErrUnsupported
			}
			return r.Reports(ctx, 0)
		}
	})
	return ui.NewMemoFunc(func() ReportList {
		if d := d.Get(); d.Ready && d.Err == nil {
			*last = ReportList{d.Value, true}
		}
		return *last
	}, func(x, y ReportList) bool { return reflect.DeepEqual(x, y) })
}

// A phone's Reports tab shows how many are not read, whatever tab is open.
func init() {
	nui.PhoneReports = func(a *nui.App) {
		unread := unreadReports(a)
		told := func(n int) { a.TabBadge("reports", n) }
		told(ui.Untrack(unread))
		ui.Watch(unread, func(n, _ int) { told(n) })
	}
}

// unreadReports is how many of them the person has not read (the blue
// dots).
func unreadReports(a *nui.App) func() int {
	all := reportsOf(a, a)
	return func() int {
		n := 0
		for _, r := range all.Get().List {
			if a.ReportUnread(r) {
				n++
			}
		}
		return n
	}
}

// ReloadReports reads them again: one was answered.
func ReloadReports(a *nui.App, w *client.Workspace) { a.Reload(reportsKey(w)) }
