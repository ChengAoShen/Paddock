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

// state is the page's: the drawer, the rule whose Run now waits for a
// yes, the last error of an action on the rules.
type state struct {
	dr    *drawer
	run   *client.AutoRule
	err   string
	event string // the ?event= the drawer was opened for
}

// planState is what outlives the page's elements (the tests read the
// editor and the drawer it has open).
type planState struct {
	lastEditor *editor
	lastDrawer *drawer
}

func pageStateOf(a *nui.App) *planState { return nui.StateOf[planState](a, "pages.plan", nil) }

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

// do runs an action on the rules, then reads them again.
func do(p *nui.Page, st *state, act func(ctx context.Context, r client.WorkspaceAPI) error, after func()) {
	doErr(p, st, act, func(err error) {
		if err == nil && after != nil {
			after()
		}
	})
}

// doErr is do for an action whose caller hears of a failure too.
func doErr(p *nui.Page, st *state, act func(ctx context.Context, r client.WorkspaceAPI) error, done func(error)) {
	p.App.DoErr(func(ctx context.Context, s client.Source) error {
		r, err := source(s)
		if err != nil {
			return err
		}
		return act(ctx, r)
	}, func(err error) {
		if err == nil {
			st.err = ""
			p.App.Reload(rulesKey)
			p.App.Reload(runsKey)
		} else {
			st.err = nui.ErrText(err)
		}
		done(err)
	})
}

// can is what this device may do on the Hub.
func can(w *client.Workspace, need string) bool {
	rank := map[string]int{"view": 1, "approve": 2, "full": 3}
	p := "full"
	if w != nil && w.Hub.Perm != "" {
		p = w.Hub.Perm
	}
	return rank[p] >= rank[need]
}

// editable: this device makes and changes rules (a computer that may use
// the Hub in full). Events are edited wherever the Hub is used in full.
func editable(p *nui.Page, w *client.Workspace) bool { return !p.Phone && can(w, "full") }

func view(c *ui.Context, p *nui.Page) {
	root := ui.Column(c).Gap(nui.PageGap)
	st := ui.Local(root, "plan", func() state { return state{} })
	w := p.Workspace()
	root.Children(func() {
		if w == nil {
			nui.Loading(c)
			return
		}
		rules := nui.Load(p.App, rulesKey, loadRules)
		// A rule another page left (nui.EditRule): taken whatever this
		// device may do, so it does not open by itself later.
		if r, ok := nui.TakePendingRule(p.App); ok && editable(p, w) {
			st.dr = ruleDrawer(w, r)
		}
		if p.Query("new") == "1" {
			if can(w, "full") {
				st.dr = newDrawer(w, p)
				// The board's 加入计划…: the agent it goes to, picked.
				if sid := p.Query("target"); sid != "" {
					st.dr.target(w, sid)
				}
			}
			p.Replace(withTab(p, ""))
		}
		if id := p.Query("event"); id != st.event {
			st.event = id
			if i := eventIndex(w, id); i >= 0 {
				st.dr = eventDrawer(w.Events[i])
			}
		}
		tab := tabCal
		if p.Query("tab") == tabRules {
			tab = tabRules
		}
		head(c, p, st, w, tab)
		ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
			chosen := tab
			opts := []nui.Option{{Value: tabCal, Label: nui.T("Calendar"), Icon: "schedule"},
				{Value: tabRules, Label: nui.T("Rules"), Icon: "bolt"}}
			if p.Phone {
				// Across the width, its halves equal (SPEC §5): the rules are
				// reached here on a phone.
				kit.SegmentedFull(c, &chosen, opts)
			} else {
				// What each tab holds is the switch's hover tip (SPEC
				// §11.3), not a grey line beside it.
				kit.Segmented(c, &chosen, opts).Tooltip(nui.T("Calendar") + ": " + nui.T("What happens at a time · the rules' next runs are here too") + "\n" +
					nui.T("Rules") + ": " + nui.T("What starts when something happens · each run leaves a mark on the calendar"))
			}
			if chosen != tab {
				t := ""
				if chosen == tabRules {
					t = tabRules
				}
				p.Replace(withTab(p, t))
				tab = chosen
			}
		})
		rs := []client.AutoRule{}
		if rules.Ready && rules.Err == nil {
			rs = rules.Value
		}
		if rules.Ready && len(rs) == 0 && len(w.Events) == 0 {
			empty(c, p, st, w)
		} else if tab == tabRules {
			ruleList(c, p, st, w)
		} else {
			calendar(c, p, st, w, rs)
		}
		drawerView(c, p, st, w)
		confirmRun(c, p, st, w)
	})
}

// withTab is the page's path on tab ("" the calendar).
func withTab(p *nui.Page, tab string) string {
	if tab == "" {
		return "/plan"
	}
	return "/plan?tab=" + url.QueryEscape(tab)
}

// head is the title and New plan… (the phone's: its large title, New).
func head(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, tab string) {
	newPlan := func() { st.dr = newDrawer(w, p) }
	if p.Phone {
		if can(w, "full") && p.BarAction(nui.T("New plan"), "plus", newPlan) {
			nui.PhoneTitle(c, p, nui.T("Plan"))
			return
		}
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			nui.PhoneTitle(c, p, nui.T("Plan"))
			ui.Spacer(c)
			if can(w, "full") && nui.Btn(c, nui.T("New plan"), "plus", nui.BtnPrimary, nui.BtnSm).Clicked() {
				newPlan()
			}
		})
		return
	}
	// "Today and the next 7 days" says what the calendar shows; the rules
	// are not a span of days.
	sub := nui.T("Today and the next 7 days")
	if tab == tabRules {
		sub = ""
	}
	nui.PageHead(c, nui.T("Plan"), sub, func() {
		if can(w, "full") && nui.Btn(c, nui.T("New plan…"), "plus", nui.BtnPrimary, nui.BtnSm).Clicked() {
			newPlan()
		}
	}).MarginBottom(0) // the column's gap is the head's
}

func eventIndex(w *client.Workspace, id string) int {
	if id == "" {
		return -1
	}
	for i, e := range w.Events {
		if e.ID == id {
			return i
		}
	}
	return -1
}
