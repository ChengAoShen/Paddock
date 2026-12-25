package plan

import (
	"cmp"
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The drawer: every edit of the page happens in it (a sheet on a phone).
// A new plan starts with one sentence of what to do, then 定时 (at a time:
// a schedule rule, or a deadline) or 当某件事发生 (a rule an event
// starts), then the fields those need. An event, a rule, the quota resets
// of a day and the other runs open in it too.

// plan is a new plan to fill in: a rule, or (deadline) an event.
type plan struct {
	say      string
	deadline bool
	rule     editor
	event    eventEditor
}

// newPlan is an empty one, for the agent session ("" a new one).
func newPlan(w *client.Workspace, session string) plan {
	r := client.AutoRule{}
	r.Where.Place = session
	return plan{rule: newEditor(w, r), event: newEventEditor(w, client.Deadline{StartPolicy: "when_quota", DeadlineAt: time.Now().Add(4 * time.Hour), SessionID: session})}
}

// planFrom is a new plan filled in from a template.
func planFrom(w *client.Workspace, t template) plan {
	x := newPlan(w, "")
	switch {
	case t.event != nil:
		x.say, x.deadline, x.event = t.event.Title, true, newEventEditor(w, *t.event)
	case t.rule != nil:
		x.say, x.rule = t.rule.What.Text, newEditor(w, *t.rule)
	}
	return x
}

// wrong is what is missing or went wrong, at a drawer's end.
func wrong(text func() string) {
	nui.ShownLine(text, nil, s.FontSize(nui.FSSm), s.TextColor(nui.Tok().RedFG))
}

// sayBox is the one sentence first: what to do.
func sayBox(v *ui.Signal[string], placeholder func() string) {
	nui.TextAreaBox(v, placeholder).Lines(3, 10).Style(s.FontSize(nui.FS))
}

// openNew opens the drawer of a new plan.
func (p *page) openNew(x plan) {
	p.OpenDialog(func(open *ui.Signal[bool]) {
		say, deadline := ui.NewSignal(x.say), ui.NewSignal(x.deadline)
		r, e := p.ruleForm(x.rule, say), p.eventForm(x.event, say)
		kit.Drawer(open, nui.T("New plan"), func(func()) {
			nui.SectLabel(nui.T("What should it do? Say it in a sentence"))
			sayBox(say, func() string { return nui.T("For example: finish the sign-in page by Friday, with the tests passing") })
			clock := func() bool { return deadline.Get() || r.clock() }
			p.startSeg(clock, func(on bool) {
				if !on {
					deadline.Set(false)
				}
				r.setClock(on)
			})
			ui.Show(clock, func() {
				p.seg()(func() string {
					if deadline.Get() {
						return "deadline"
					}
					return "repeat"
				}, nui.Opts("repeat", nui.T("Repeats"), "deadline", nui.T("One deadline")), func(v string) { deadline.Set(v == "deadline") })
			})
			ui.Show(deadline, e.fields, r.fields)
			wrong(func() string {
				if deadline.Get() {
					return e.err.Get()
				}
				return r.wrong()
			})
		}, nui.DialogFoot(nui.T("Save"), nui.BtnPrimary, e.busy.Get, func() {
			done := func() { open.Set(false) }
			if deadline.Peek() {
				e.save(done)
			} else {
				r.save(done)
			}
		}), nui.Busy(true))
	})
}

// openRule opens the drawer of a rule: its form, or, for a device that may
// not change it, the rule to read.
func (p *page) openRule(r client.AutoRule) {
	edit := ui.Untrack(p.full)
	title := nui.T("Edit rule")
	if r.ID == "" {
		title = nui.T("New rule")
	}
	p.OpenDialog(func(open *ui.Signal[bool]) {
		leave := func() { open.Set(false) }
		say := ui.NewSignal(r.What.Text)
		f := p.ruleForm(newEditor(p.now(), r), say)
		body := func(func()) {
			if edit {
				sayBox(say, func() string { return whatPlaceholder(f.d.Get().r.What.Do) })
				if kindOf(f.d.Peek().trigger()) != "" {
					p.startSeg(f.clock, f.setClock)
				}
				f.fields()
				nui.FieldRow(nui.T("Name"), func() {
					nui.TextBox(f.d.text(func(e *editor) *string { return &e.r.Name }), nui.T("Optional")).Style(wide)
				})
			} else {
				sentence(func() []part { return sentenceParts(p.Workspace(), r) })
				ui.Text(r.What.Text).Style(s.FontSize(nui.FS), s.TextColor(nui.Tok().Text)).Selectable()
				p.ruleMeta(func() client.AutoRule { return r })
			}
			if r.ID != "" {
				runs := p.runsOf(func(l []client.AutoRuleRun) []client.AutoRuleRun { return runsOfRule(l, r.ID) })
				ui.Show(func() bool { return len(runs()) > 0 }, func() {
					nui.SectLabel(nui.T("Recent runs"))
					p.runList(runs, false, leave)
				})
			}
			wrong(f.wrong)
		}
		kit.Drawer(open, title, body, func(done func()) {
			if r.ID != "" && nui.Can(p.now(), "approve") {
				nui.Btn(nui.T("Run now"), "", nui.BtnDefault, nui.BtnMd).OnClick(func() { p.runNow(r) })
			}
			if !edit {
				ui.Spacer()
				nui.Btn(nui.T("Close"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
				return
			}
			if r.ID != "" {
				nui.Btn(nui.T("Delete…"), "", nui.BtnDanger, nui.BtnMd).OnClick(func() { p.deleteRule(r, leave) })
			}
			ui.Spacer()
			nui.DialogFoot(nui.T("Save"), nui.BtnPrimary, nil, func() { f.save(leave) })(done)
		}, nui.Busy(true))
	})
}

func runsOfRule(l []client.AutoRuleRun, id string) []client.AutoRuleRun {
	var out []client.AutoRuleRun
	for _, x := range l {
		if x.Rule == id {
			out = append(out, x)
		}
	}
	return out
}

// whatPlaceholder is what the box asks for, by what the rule does.
func whatPlaceholder(do string) string {
	switch do {
	case client.DoGoal:
		return nui.T("What should be true when it is done?")
	case client.DoHandoff:
		return nui.T("A note to go with the result (optional)")
	case client.DoReview:
		return nui.T("What the reviewer should look at (optional)")
	}
	return nui.T("What should the agent do each time?")
}

// openEvent opens the drawer of the event id. Opened by a link
// (?event=), the page is itself again once it closes.
func (p *page) openEvent(id string) {
	w := p.now()
	i := eventIndex(w, id)
	if i < 0 {
		return
	}
	e, edit := w.Events[i], ui.Untrack(p.full)
	p.OpenDialog(func(open *ui.Signal[bool]) {
		leave := func() { open.Set(false) }
		ui.Watch(open.Get, func(on, _ bool) {
			if !on && ui.Untrack(p.Route.Active) && ui.Untrack(func() string { return p.Query("event") }) != "" {
				p.Replace(withTab(ui.Untrack(func() string { return p.Query("tab") })))
			}
		})
		title := ui.NewSignal(e.Title)
		f := p.eventForm(newEventEditor(w, e), title)
		kit.Drawer(open, cmp.Or(e.Title, nui.T("Edit event")), func(func()) {
			p.eventStatus(e, leave)
			if !edit {
				eventRead(w, e)
				return
			}
			nui.TextBox(title, nui.T("Title")).Disabled(f.busy)
			f.fields()
			wrong(f.err.Get)
		}, func(done func()) {
			if !edit {
				nui.Btn(nui.T("Close"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
				return
			}
			if e.Status != "done" {
				nui.Btn(nui.T("Mark done"), "", nui.BtnDefault, nui.BtnMd).Disabled(f.busy).OnClick(func() {
					f.run(func(ctx context.Context, api client.WorkspaceAPI) error {
						_, err := api.UpdateDeadline(ctx, id, map[string]any{"status": "done"})
						return err
					}, leave)
				})
			}
			nui.Btn(nui.T("Delete…"), "", nui.BtnDanger, nui.BtnMd).Disabled(f.busy).OnClick(func() {
				p.App.Confirm(nui.Question{Title: nui.T("Delete “{0}”?", e.Title), Text: nui.T("The plan goes. What it started stays."), OK: nui.T("Delete"), Do: func() {
					f.run(func(ctx context.Context, api client.WorkspaceAPI) error { return api.DeleteDeadline(ctx, id) }, leave)
				}})
			})
			ui.Spacer()
			nui.DialogFoot(nui.T("Save"), nui.BtnPrimary, f.busy.Get, func() { f.save(leave) })(done)
		}, nui.Busy(edit))
	})
}

// openResets shows the quota resets of a day, each with its accounts.
func (p *page) openResets(it Item) {
	k := nui.Tok()
	p.OpenDialog(func(open *ui.Signal[bool]) {
		kit.Drawer(open, it.Title, func(func()) {
			for _, r := range it.Resets {
				ui.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
					ui.Text(r.At.Local().Format("15:04")).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.Width(52), s.NoShrink(true)).Tooltip(nui.FullTime(r.At))
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(r.Title).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text))
						if len(r.Accounts) > 1 {
							for _, a := range r.Accounts {
								nui.Faint(a)
							}
						}
					})
				})
			}
			if len(it.Resets) == 1 && it.Source != "" {
				ui.Text(it.Source).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
			}
		}, func(done func()) {
			nui.Btn(nui.T("Open quotas"), "", nui.BtnDefault, nui.BtnMd).OnClick(func() { done(); p.Go("/quotas") })
			nui.Btn(nui.T("Close"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
		})
	})
}

// openRuns shows the runs of no rule listed.
func (p *page) openRuns() {
	p.OpenDialog(func(open *ui.Signal[bool]) {
		kit.Drawer(open, nui.T("Other runs"), func(func()) {
			p.runList(p.runsOf(func(l []client.AutoRuleRun) []client.AutoRuleRun { return otherRunsOf(loaded(p.rules), l) }), true, func() { open.Set(false) })
		}, func(done func()) { nui.Btn(nui.T("Close"), "", nui.BtnDefault, nui.BtnMd).OnClick(done) })
	})
}
