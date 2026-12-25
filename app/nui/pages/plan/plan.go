// Package plan is the Plan page (计划, docs/SPEC-界面.md §5): what happens
// by itself, in two views under one segmented control. 日历 is today and
// the next 7 days as a stream of what comes (deadlines, the planned start
// of pending work, quota resets, the rules' next runs); 规则 lists the
// rules (client.AutoRule, the Hub runs them), one sentence each. Every
// edit happens in a drawer at the right (a sheet on a phone): a new plan,
// an event, a rule. With no plan at all, three templates fill the drawer
// in one click.
//
// Other pages open the rule editor with nui.EditRule; /schedule and /rules
// lead here (redirect.go).
package plan

import (
	"context"
	"net/url"
	"reflect"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "plan", Title: "Plan", View: view})
}

const (
	rulesKey = "auto-rules"
	runsKey  = "auto-rule-runs"
)

// The tabs.
const (
	tabCal   = "cal"
	tabRules = "rules"
)

// page is the page while it shows.
type page struct {
	*nui.Page
	rules *nui.Loaded[[]client.AutoRule]
	err   *ui.Signal[string] // of the last action on the rules
}

func source(s client.Source) (client.WorkspaceAPI, error) {
	r, ok := s.(client.WorkspaceAPI)
	if !ok {
		return nil, client.ErrUnsupported
	}
	return r, nil
}

func loadRules(ctx context.Context, s client.Source) ([]client.AutoRule, error) {
	r, err := source(s)
	if err != nil {
		return nil, err
	}
	return r.AutoRules(ctx)
}

func loadRuns(ctx context.Context, s client.Source) ([]client.AutoRuleRun, error) {
	r, err := source(s)
	if err != nil {
		return nil, err
	}
	return r.AutoRuleRuns(ctx, "")
}

// do runs an action on the rules, then reads them again; done (nil: none)
// hears how it went.
func (p *page) do(act func(ctx context.Context, r client.WorkspaceAPI) error, done func(error)) {
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		r, err := source(src)
		if err != nil {
			return err
		}
		return act(ctx, r)
	}, func(err error) {
		if err == nil {
			p.err.Set("")
			p.App.Reload(rulesKey)
			p.App.Reload(runsKey)
		} else {
			p.err.Set(nui.ErrText(err))
		}
		if done != nil {
			done(err)
		}
	})
}

// full: this device makes and changes plans, a phone too.
func (p *page) full() bool { return nui.Can(p.Workspace(), "full") }

// loaded are the rules read, none until then.
func loaded(d *nui.Loaded[[]client.AutoRule]) []client.AutoRule {
	if v := d.Get(); v.Ready && v.Err == nil {
		return v.Value
	}
	return nil
}

// now is the workspace as it is, for a handler or what is made once.
func (p *page) now() *client.Workspace { return ui.Untrack(p.App.Workspace) }

// rule follows the rule id.
func (p *page) rule(id string) *ui.Memo[client.AutoRule] {
	var last client.AutoRule // as it was, should it go while it shows
	return ui.NewMemoFunc(func() client.AutoRule {
		for _, r := range loaded(p.rules) {
			if r.ID == id {
				last = r
			}
		}
		return last
	}, func(a, b client.AutoRule) bool { return reflect.DeepEqual(a, b) })
}

func view(np *nui.Page) {
	p := &page{Page: np, rules: nui.Load(np.App, rulesKey, loadRules), err: ui.NewSignal("")}
	ui.Column().Style(s.Gap(nui.PageGap)).Children(func() {
		ui.Show(func() bool { return p.Workspace() == nil }, func() { nui.Loading() }, p.view)
	})
}

func (p *page) view() {
	tab := func() string {
		if p.Query("tab") == tabRules {
			return tabRules
		}
		return tabCal
	}
	p.asked()
	p.head(tab)
	p.tabs(tab)
	none := func() bool {
		return p.rules.Ready() && len(loaded(p.rules)) == 0 && len(p.Workspace().Events) == 0
	}
	ui.Show(none, p.empty, func() {
		ui.Show(func() bool { return tab() == tabRules }, p.ruleList, p.calendar)
	})
}

// asked opens what the page was opened for: a rule another page left
// (nui.EditRule), a new plan (?new=1), an event (?event=).
func (p *page) asked() {
	ui.Watch(func() string { return p.Query("tab") }, func(_, _ string) {
		// Taken whatever this device may do, so it does not open later by
		// itself.
		if r, ok := nui.TakePendingRule(p.App); ok && ui.Untrack(p.full) {
			p.openRule(r)
		}
	})
	ui.Watch(func() string { return p.Query("new") }, func(v, _ string) {
		if v != "1" {
			return
		}
		if ui.Untrack(p.full) {
			// The board's 加入计划…: the agent it goes to, picked.
			p.openNew(newPlan(ui.Untrack(p.Workspace), ui.Untrack(func() string { return p.Query("target") })))
		}
		p.Replace(withTab(""))
	})
	ui.Watch(func() string {
		if id := p.Query("event"); eventIndex(p.Workspace(), id) >= 0 {
			return id
		}
		return ""
	}, func(id, _ string) {
		if id != "" {
			p.openEvent(id)
		}
	})
}

// withTab is the page's path on tab ("" the calendar).
func withTab(tab string) string {
	if tab == "" || tab == tabCal {
		return "/plan"
	}
	return "/plan?tab=" + url.QueryEscape(tab)
}

// tabs is the switch between the two views.
func (p *page) tabs(tab func() string) {
	opts := []nui.Option{{Value: tabCal, Label: nui.T("Calendar"), Icon: "schedule"}, {Value: tabRules, Label: nui.T("Rules"), Icon: "bolt"}}
	choose := func(v string) { p.Replace(withTab(v)) }
	if p.Phone {
		// Across the width, its halves equal (SPEC §5): the rules are
		// reached here on a phone.
		kit.SegmentedFull(tab, opts, choose)
		return
	}
	// What each tab holds is the switch's hover tip (SPEC §11.3), not a
	// grey line beside it.
	kit.Segmented(tab, opts, choose).Style(s.AlignSelf(s.Start)).Tooltip(nui.T("Calendar") + ": " + nui.T("What happens at a time · the rules' next runs are here too") + "\n" +
		nui.T("Rules") + ": " + nui.T("What starts when something happens · each run leaves a mark on the calendar"))
}

// head is the title and New plan… (the phone's: its large title, New).
func (p *page) head(tab func() string) {
	add := func() { p.openNew(newPlan(p.now(), "")) }
	if p.Phone {
		row := func(end func()) {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				nui.PhoneTitle(p.Page, nui.T("Plan"))
				ui.Spacer()
				end()
			})
		}
		ui.Show(p.full, func() {
			if p.BarAction(nui.T("New plan"), "plus", add) {
				nui.PhoneTitle(p.Page, nui.T("Plan"))
				return
			}
			row(func() { nui.Btn(nui.T("New plan"), "plus", nui.BtnPrimary, nui.BtnSm).OnClick(add) })
		}, func() { row(func() {}) })
		return
	}
	// "Today and the next 7 days" says what the calendar shows; the rules
	// are not a span of days.
	nui.PageHead(nui.T("Plan"), func() string {
		if tab() == tabRules {
			return ""
		}
		return nui.T("Today and the next 7 days")
	}, func() {
		ui.Show(p.full, func() { nui.Btn(nui.T("New plan…"), "plus", nui.BtnPrimary, nui.BtnSm).OnClick(add) })
	}).Style(s.Margin(4, 0, 0, 0)) // the column's gap is the head's
}

func eventIndex(w *client.Workspace, id string) int {
	if id == "" {
		return -1
	}
	return slices.IndexFunc(w.Events, func(e client.Deadline) bool { return e.ID == id })
}
