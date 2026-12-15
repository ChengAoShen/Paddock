package plan

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The drawer: every edit of the page happens in it (a sheet on a phone).
// A new plan starts with one sentence of what to do, then 定时 (at a time:
// a schedule rule, or a deadline) or 当某件事发生 (a rule an event
// starts), then the fields those need. An event, a rule, a quota reset
// and the other runs open in it too.

// What the drawer shows.
const (
	drNew   = "new"
	drEvent = "event"
	drRule  = "rule"
	drQuota = "quota"
	drRuns  = "runs"
)

// What a new plan is.
const (
	whenTime  = "time"  // 定时
	whenEvent = "event" // 当某件事发生
	// At a time: a rule that repeats, or one deadline.
	timeRepeat   = "repeat"
	timeDeadline = "deadline"
)

type drawer struct {
	mode string
	open bool
	// wasRule: a new plan's sentence was the rule's task last frame; it
	// moves to the event's title and back as the choice changes.
	wasRule bool
	// A new plan's choices.
	when, at string
	rule     *editor // a rule's (a new plan's rule too)
	ev       *eventEditor
	item     Item // a quota reset's
	// deleting: Delete was pressed, and asks.
	deleting bool
}

func newDrawer(w *client.Workspace, p *nui.Page) *drawer {
	d := &drawer{mode: drNew, open: true, when: whenTime, at: timeRepeat, wasRule: true,
		rule: newEditor(w, client.AutoRule{}), ev: newEventEditor(client.Deadline{StartPolicy: "when_quota", DeadlineAt: time.Now().Add(4 * time.Hour)})}
	return d
}

func ruleDrawer(w *client.Workspace, r client.AutoRule) *drawer {
	e := newEditor(w, r)
	return &drawer{mode: drRule, open: true, rule: e}
}

func eventDrawer(e client.Deadline) *drawer {
	return &drawer{mode: drEvent, open: true, ev: newEventEditor(e)}
}

func quotaDrawer(it Item) *drawer { return &drawer{mode: drQuota, open: true, item: it} }

func runsDrawer() *drawer { return &drawer{mode: drRuns, open: true} }

// newFrom is a new plan's drawer filled in from a template.
func newFrom(w *client.Workspace, p *nui.Page, t template) *drawer {
	d := newDrawer(w, p)
	switch {
	case t.event != nil:
		d.when, d.at = whenTime, timeDeadline
		d.ev = newEventEditor(*t.event)
	case t.rule != nil:
		d.rule = newEditor(w, *t.rule)
		d.when = whenEvent
		if kindOf(d.rule.trigger()) == kindTime {
			d.when = whenTime
		}
	}
	d.wasRule = d.isRule()
	return d
}

// isRule: the drawer saves a rule.
func (d *drawer) isRule() bool {
	return d.mode == drRule || d.mode == drNew && (d.when == whenEvent || d.at == timeRepeat)
}

// busy: something is typed or being saved; a press outside does not
// close it.
func (d *drawer) busy() bool {
	return d.mode == drNew || d.mode == drRule || d.mode == drEvent && (d.ev.busy || d.ev.event.ID == "")
}

func (d *drawer) title() string {
	switch d.mode {
	case drNew:
		return nui.T("New plan")
	case drRule:
		if d.rule.r.ID == "" {
			return nui.T("New rule")
		}
		return nui.T("Edit rule")
	case drEvent:
		if d.ev.event.ID == "" {
			return nui.T("New event")
		}
		return cmp.Or(d.ev.event.Title, nui.T("Edit event"))
	case drQuota:
		return d.item.Title
	}
	return nui.T("Other runs")
}

func drawerView(c *ui.Context, p *nui.Page, st *state, w *client.Workspace) {
	d := st.dr
	if d == nil {
		return
	}
	pageStateOf(p.App).lastDrawer = d
	if d.rule != nil {
		pageStateOf(p.App).lastEditor = d.rule
	}
	kit.Drawer(c.Key("plan-drawer:"+d.mode), &d.open, d.title(), func() { drawerBody(c, p, st, w, d) },
		func() { drawerFoot(c, p, st, w, d) }, nui.Busy(d.busy()))
	if !d.open && st.dr == d {
		st.dr = nil
		if p.Query("event") != "" {
			st.event = ""
			p.Replace(withTab(p, p.Query("tab")))
		}
	}
}

// sayBox is the one sentence first: what to do.
func sayBox(c *ui.Context, v *string, ph string, read bool) {
	if read {
		ui.Text(c, *v).FontSize(nui.FS).TextColor(nui.Tok(c).Text).Selectable()
		return
	}
	nui.TextAreaBox(c.Key("say"), v, ph).Lines(3, 10).FontSize(nui.FS)
}

func drawerBody(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, d *drawer) {
	k := nui.Tok(c)
	switch d.mode {
	case drNew:
		nui.SectLabel(c, nui.T("What should it do? Say it in a sentence"))
		if r := d.isRule(); r != d.wasRule {
			if r {
				d.rule.r.What.Text = d.ev.event.Title
			} else {
				d.ev.event.Title = d.rule.r.What.Text
			}
			d.wasRule = r
		}
		target := &d.ev.event.Title
		if d.isRule() {
			target = &d.rule.r.What.Text
		}
		sayBox(c, target, nui.T("For example: finish the sign-in page by Friday, with the tests passing"), false)
		// Not "When": its first choice is "At a time" (时间), the label
		// and the choice said the same word.
		nui.SectLabel(c, nui.T("What starts it"))
		was := d.when
		// On a phone the choices share the sheet's width: side by side at
		// their own widths they ran out of it.
		segOf(p)(c.Key("when"), &d.when, nui.Opts(whenTime, nui.T("At a time"), whenEvent, nui.T("When something happens")))
		if d.when != was {
			switch {
			case d.when == whenEvent && kindOf(d.rule.trigger()) == kindTime:
				d.rule.setTrigger("git")
			case d.when == whenTime && kindOf(d.rule.trigger()) != kindTime:
				d.rule.setTrigger("daily")
			}
			d.rule.follow = false
		}
		if d.when == whenTime {
			segOf(p)(c.Key("at"), &d.at, nui.Opts(timeRepeat, nui.T("Repeats"), timeDeadline, nui.T("One deadline")))
		}
		if d.isRule() {
			ruleFields(c, p, w, d.rule)
		} else {
			eventFields(c, p, w, d.ev)
		}
	case drRule:
		e := d.rule
		if !editable(p, w) {
			sentence(c, sentenceSpans(c, w, e.r))
			sayBox(c, &e.r.What.Text, "", true)
			ruleMeta(c, w, e.r)
		} else {
			sentence(c, sentenceSpans(c, w, mustRule(e)))
			sayBox(c, &e.r.What.Text, whatPlaceholder(e), false)
			ruleFields(c, p, w, e)
			nui.FieldRow(c, nui.T("Name"), func() {
				nui.TextBox(c, &e.r.Name, nui.T("Optional")).Grow(1).MinWidth(0)
			})
		}
		if e.r.ID != "" {
			runs := nui.Load(p.App, runsKey, loadRuns)
			var mine []client.AutoRuleRun
			if runs.Ready && runs.Err == nil {
				for _, r := range runs.Value {
					if r.Rule == e.r.ID {
						mine = append(mine, r)
					}
				}
			}
			if len(mine) > 0 {
				nui.SectLabel(c, nui.T("Recent runs"))
				runList(c, p, w, mine, false)
			}
		}
	case drEvent:
		if d.ev.event.ID != "" {
			eventStatus(c, p, w, d.ev.event)
		}
		if can(w, "full") {
			nui.TextBox(c.Key("title"), &d.ev.event.Title, nui.T("Title")).Disabled(d.ev.busy)
			eventFields(c, p, w, d.ev)
		} else {
			eventRead(c, w, d.ev.event)
		}
	case drQuota:
		for _, a := range d.item.Accounts {
			ui.Text(c.Key(a), a).FontSize(nui.FSSm).TextColor(k.Text)
		}
		nui.Faint(c, nui.FullTime(d.item.At))
		if d.item.Source != "" {
			ui.Text(c, d.item.Source).FontSize(nui.FSSm).TextColor(k.Text2)
		}
	case drRuns:
		runs := nui.Load(p.App, runsKey, loadRuns)
		rules := nui.Load(p.App, rulesKey, loadRules)
		if runs.Ready && rules.Ready && runs.Err == nil && rules.Err == nil {
			runList(c, p, w, otherRunsOf(rules.Value, runs.Value), true)
		}
	}
	if d.mode == drNew || d.mode == drRule || d.mode == drEvent {
		var msg string
		switch {
		case d.isRule() && d.rule.err != "":
			msg = d.rule.err
		case d.isRule() && d.rule.tried:
			_, missing := d.rule.rule()
			msg = missing.msg
		case !d.isRule() && d.ev.err != "":
			msg = d.ev.err
		}
		if msg != "" {
			ui.Text(c, msg).FontSize(nui.FSSm).TextColor(k.RedFG)
		}
	}
}

// mustRule is the form's rule, whole even where something is missing.
func mustRule(e *editor) client.AutoRule {
	r, _ := e.rule()
	return r
}

func whatPlaceholder(e *editor) string {
	switch e.r.What.Do {
	case client.DoGoal:
		return nui.T("What should be true when it is done?")
	case client.DoHandoff:
		return nui.T("A note to go with the result (optional)")
	case client.DoReview:
		return nui.T("What the reviewer should look at (optional)")
	}
	return nui.T("What should the agent do each time?")
}

// ruleFields are the rule editor's: the sentence's pickers, the chosen
// trigger's fields, a new team's or a review's.
func ruleFields(c *ui.Context, p *nui.Page, w *client.Workspace, e *editor) {
	if e.where == "new" && (e.r.What.Do == client.DoHandoff || e.r.What.Do == client.DoReview) {
		e.r.What.Do = client.DoTask // only an agent that is there can be handed or reviewed
	}
	// e.where and 交给谁 say the same: either may have changed (a
	// template, the board's 加入计划…, a click).
	if e.where == "place" {
		e.who.to = toExisting
	} else {
		e.who.to = toNew
	}
	whoFields(c, p, w, e.who, &e.r.Where.Place)
	if e.who.to == toNew {
		e.where = "new"
	} else {
		e.where = "place"
	}
	sentenceRow(c, w, e)
	whenFields(c, w, e)
	if e.where == "new" {
		newTeamFields(c, w, e)
	}
	if e.r.What.Do == client.DoReview {
		reviewFields(c, p, w, e)
	}
}

func drawerFoot(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, d *drawer) {
	k := nui.Tok(c)
	closeBtn := func(label string) {
		if nui.Btn(c, label, "", nui.BtnDefault, nui.BtnSm).Clicked() {
			d.open = false
		}
	}
	if d.deleting {
		ui.Text(c, nui.T("Delete it?")).FontSize(nui.FSSm).TextColor(k.Text).Grow(1)
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			d.deleting = false
		}
		if nui.Btn(c, nui.T("Delete"), "", nui.BtnDanger, nui.BtnSm).Label(nui.T("Yes, delete")).Clicked() {
			deleteIt(p, st, d)
		}
		return
	}
	switch d.mode {
	case drQuota:
		if nui.Btn(c, nui.T("Open quotas"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			d.open = false
			p.Go("/quotas")
		}
		closeBtn(nui.T("Close"))
		return
	case drRuns:
		closeBtn(nui.T("Close"))
		return
	case drRule:
		r := d.rule.r
		if r.ID != "" && can(w, "approve") && nui.Btn(c, nui.T("Run now"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			rr := r
			st.run = &rr
		}
		if r.ID != "" && editable(p, w) {
			if nui.Btn(c, nui.T("Duplicate"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.dr = ruleDrawer(w, duplicate(r))
				return
			}
			if nui.Btn(c, nui.T("Delete"), "", nui.BtnDanger, nui.BtnSm).Clicked() {
				d.deleting = true
			}
		}
		ui.Spacer(c)
		if !editable(p, w) {
			closeBtn(nui.T("Close"))
			return
		}
	case drEvent:
		e := d.ev.event
		if e.ID != "" && can(w, "full") {
			if e.Status != "done" && nui.Btn(c, nui.T("Mark done"), "", nui.BtnDefault, nui.BtnSm).Disabled(d.ev.busy).Clicked() {
				id := e.ID
				runEvent(p, &d.ev.busy, func(ctx context.Context, api client.WorkspaceAPI) error {
					_, err := api.UpdateDeadline(ctx, id, map[string]any{"status": "done"})
					return err
				}, func() { d.open = false })
			}
			if nui.Btn(c, nui.T("Delete"), "", nui.BtnDanger, nui.BtnSm).Disabled(d.ev.busy).Clicked() {
				d.deleting = true
			}
		}
		ui.Spacer(c)
		if !can(w, "full") {
			closeBtn(nui.T("Close"))
			return
		}
	default:
		ui.Spacer(c)
	}
	closeBtn(nui.T("Cancel"))
	if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
		save(p, st, w, d)
	}
}

// save saves what the drawer has: a rule or an event.
func save(p *nui.Page, st *state, w *client.Workspace, d *drawer) {
	if d.isRule() {
		e := d.rule
		r, missing := e.rule()
		e.tried, e.err = true, ""
		if missing.msg != "" || e.busy {
			return
		}
		e.busy = true
		var err error
		p.App.Do(func(ctx context.Context, s client.Source) error {
			x, er := source(s)
			if er == nil {
				_, er = x.SaveAutoRule(ctx, r)
			}
			err = er
			return nil
		}, func() {
			e.busy = false
			if err != nil {
				e.err = nui.ErrText(err)
				return
			}
			d.open = false
			if st.dr == d {
				st.dr = nil
			}
			p.App.Reload(rulesKey)
			p.App.Reload(runsKey)
		})
		return
	}
	saveEvent(p, d.ev, func() {
		d.open = false
		if st.dr == d {
			st.dr = nil
		}
	})
}

// deleteIt deletes the drawer's rule or event.
func deleteIt(p *nui.Page, st *state, d *drawer) {
	switch d.mode {
	case drRule:
		id := d.rule.r.ID
		do(p, st, func(ctx context.Context, x client.WorkspaceAPI) error { return x.DeleteAutoRule(ctx, id) }, func() { d.open = false })
	case drEvent:
		id := d.ev.event.ID
		runEvent(p, &d.ev.busy, func(ctx context.Context, api client.WorkspaceAPI) error { return api.DeleteDeadline(ctx, id) },
			func() { d.open = false })
	}
}

// duplicate is a new rule like r: no id, its own webhook token, off
// until it is turned on, nothing it has done.
func duplicate(r client.AutoRule) client.AutoRule {
	out := client.AutoRule{Name: r.Name, When: r.When, Where: r.Where, What: r.What, Disabled: true}
	if out.Name != "" {
		out.Name = nui.T("{0} (copy)", nui.T(r.Name))
	}
	out.When.Token = "" // the Hub makes a new one
	out.When.Events = append([]string(nil), r.When.Events...)
	out.When.Patterns = append([]string(nil), r.When.Patterns...)
	out.Where.Members = append([]client.Member(nil), r.Where.Members...)
	return out
}

// otherRunsOf are the runs of no rule listed: a pipeline's, a deleted
// rule's.
func otherRunsOf(rules []client.AutoRule, runs []client.AutoRuleRun) []client.AutoRuleRun {
	var out []client.AutoRuleRun
	for _, r := range runs {
		if !slices.ContainsFunc(rules, func(x client.AutoRule) bool { return x.ID == r.Rule }) {
			out = append(out, r)
		}
	}
	return out
}

// ── Events ──────────────────────────────────────────────────

// eventDT is how a deadline is typed.
const eventDT = "2006-01-02 15:04"

type eventEditor struct {
	event            client.Deadline
	deadline, buffer string
	// zone is what the deadline is typed in: 我的时区 (set on the first
	// frame, when the workspace is known); who is 交给谁.
	zone string
	who  *target
	busy bool
	err  string
}

func newEventEditor(e client.Deadline) *eventEditor {
	return &eventEditor{event: e, deadline: e.DeadlineAt.Local().Format(eventDT), buffer: strconv.Itoa(e.BufferMinutes)} // retyped in 我的时区 on its first frame
}

// eventFields are an event's: its project, what it is, its deadline,
// when to start and how much before.
func eventFields(c *ui.Context, p *nui.Page, w *client.Workspace, edit *eventEditor) {
	e := &edit.event
	if edit.zone == "" {
		edit.zone = client.ZoneOr(w, "")
		if !e.DeadlineAt.IsZero() {
			edit.deadline = e.DeadlineAt.In(nui.ZoneLoc(edit.zone)).Format(eventDT)
		}
	}
	if edit.who == nil {
		edit.who = newTarget(w, e.SessionID)
	}
	whoFields(c, p, w, edit.who, &e.SessionID)
	options := nui.Opts("", nui.T("No project"))
	for _, project := range w.Projects {
		if !project.NoNewWork() || project.ID == e.ProjectID {
			options = append(options, nui.Option{Value: project.ID, Label: cmp.Or(project.Name, project.ID)})
		}
	}
	if !slices.ContainsFunc(options, func(option nui.Option) bool { return option.Value == e.ProjectID }) {
		options = append(options, nui.Option{Value: e.ProjectID, Label: e.ProjectID})
	}
	nui.FieldRow(c, nui.T("Deadline"), func() {
		nui.TextBox(c, &edit.deadline, "YYYY-MM-DD HH:MM").Font(nui.Mono).Width(160).Disabled(edit.busy)
		if t, err := time.ParseInLocation(eventDT, strings.TrimSpace(edit.deadline), nui.ZoneLoc(edit.zone)); err == nil {
			if here := nui.ZoneHere(t, edit.zone); here != "" {
				nui.Faint(c, client.ZoneLabel(edit.zone, nui.Lang() == "zh")+here)
			}
		}
	})
	nui.FieldRow(c, "", func() {
		now := time.Now().In(nui.ZoneLoc(edit.zone))
		tomorrow := now.AddDate(0, 0, 1)
		for _, preset := range []struct {
			label string
			value time.Time
		}{
			{nui.T("+4h"), now.Add(4 * time.Hour)},
			{nui.T("Tomorrow 14:00"), time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 14, 0, 0, 0, tomorrow.Location())},
			{nui.T("Friday 18:00"), friday(now)},
		} {
			if nui.Btn(c.Key(preset.label), preset.label, "", nui.BtnDefault, nui.BtnXs).Disabled(edit.busy).Clicked() {
				edit.deadline = preset.value.Format(eventDT)
			}
		}
	})
	// One 项目 only: an agent that is there brings its own (picked above
	// under 交给谁); a new agent's is chosen here.
	if edit.who.to == toExisting {
		if edit.who.project != "" {
			e.ProjectID = edit.who.project
		}
	} else {
		nui.FieldRow(c, nui.T("Project"), func() {
			nui.Dropdown(c, &e.ProjectID, options, nui.DropdownOpts{}).Disabled(edit.busy)
		})
	}
	nui.FieldRow(c, nui.T("Start"), func() {
		nui.Dropdown(c, &e.StartPolicy, nui.Opts("now", nui.T("Now"), "when_quota", nui.T("When quota is available"),
			"before_deadline", nui.T("Before deadline")), nui.DropdownOpts{}).Disabled(edit.busy)
	})
	nui.FieldRow(c, nui.T("Buffer minutes"), func() {
		nui.TextBox(c, &edit.buffer, "60").Width(72).Disabled(edit.busy)
	})
	nui.TextAreaBox(c.Key("description"), &e.Description, nui.T("Description")).Lines(2, 5).Disabled(edit.busy)
	nui.TextAreaBox(c.Key("spec"), &e.DeliverableSpec, nui.T("Deliverable spec")).Lines(2, 5).Disabled(edit.busy)
	nui.FieldRow(c, "", func() {
		check(c, &e.AutoApprove, nui.T("Auto-approve"))
	})
}

// friday is the next Friday at 18:00 (today's, before then).
func friday(now time.Time) time.Time {
	d := (int(time.Friday) - int(now.Weekday()) + 7) % 7
	t := time.Date(now.Year(), now.Month(), now.Day()+d, 18, 0, 0, 0, now.Location())
	if !t.After(now) {
		t = t.AddDate(0, 0, 7)
	}
	return t
}

// eventStatus is an existing event's state and what it links to.
func eventStatus(c *ui.Context, p *nui.Page, w *client.Workspace, e client.Deadline) {
	ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
		kit.Pill(c, statusWord(e.Status), statusState(e.Status))
		if e.TaskID != "" && nui.Btn(c, nui.T("Open task"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
			p.Go("/board?task=" + url.QueryEscape(e.TaskID))
		}
		for _, item := range w.Deliverables {
			if item.EventID == e.ID && !item.Hidden && nui.Btn(c.Key(item.ID), item.Title, "", nui.BtnGhost, nui.BtnXs).Clicked() {
				p.Go("/deliverables/" + url.PathEscape(item.ID))
			}
		}
	})
	if e.Status == "at_risk" && e.RiskReason != "" {
		ui.Text(c, e.RiskReason).FontSize(nui.FSXs).TextColor(nui.Tok(c).RedFG)
	}
	if e.Status == "failed" && e.Error != "" {
		ui.Text(c, e.Error).FontSize(nui.FSXs).TextColor(nui.Tok(c).RedFG)
	}
	targetLine(c, w, e.SessionID)
}

// eventRead is an event for a device that may not change it.
func eventRead(c *ui.Context, w *client.Workspace, e client.Deadline) {
	field := func(label, text string) {
		if text == "" {
			return
		}
		nui.FieldRow(c, label, func() { ui.Text(c, text).FontSize(nui.FSSm).TextColor(nui.Tok(c).Text).Selectable() })
	}
	field(nui.T("Deadline"), nui.FullTime(e.DeadlineAt))
	if name, _, gone := targetName(w, e.SessionID); e.SessionID != "" {
		if gone {
			name = nui.T("The target agent no longer exists")
		}
		field(nui.T("Who does it"), name)
	}
	field(nui.T("Planned start"), nui.FullTime(e.PlannedStart))
	field(nui.T("Description"), e.Description)
	field(nui.T("Deliverable spec"), e.DeliverableSpec)
}

func statusState(s string) kit.State {
	switch s {
	case "running":
		return kit.Run
	case "review":
		return kit.Wait
	case "at_risk":
		return kit.Err
	case "done":
		return kit.Done
	case "failed":
		return kit.Err
	}
	return kit.Idle
}

func statusWord(s string) string {
	switch s {
	case "running":
		return nui.T("Running")
	case "review":
		return nui.T("In review")
	case "at_risk":
		return nui.T("At risk")
	case "done":
		return nui.T("Done")
	case "failed":
		return nui.T("Failed")
	}
	return nui.T("Pending")
}

func saveEvent(p *nui.Page, edit *eventEditor, done func()) {
	e := edit.event
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" {
		edit.err = nui.T("Enter an event title.")
		return
	}
	deadline, err := time.ParseInLocation(eventDT, strings.TrimSpace(edit.deadline), nui.ZoneLoc(client.ZoneOr(nil, edit.zone)))
	if err != nil {
		edit.err = nui.T("Enter a deadline as YYYY-MM-DD HH:MM.")
		return
	}
	buffer, err := strconv.Atoi(strings.TrimSpace(edit.buffer))
	if err != nil || buffer < 0 {
		edit.err = nui.T("Enter a non-negative buffer in minutes.")
		return
	}
	e.DeadlineAt, e.BufferMinutes = deadline, buffer
	if edit.who != nil && edit.who.to == toExisting && e.SessionID == "" {
		edit.err = nui.T("Choose the agent it goes to.")
		return
	}
	edit.err = ""
	runEvent(p, &edit.busy, func(ctx context.Context, api client.WorkspaceAPI) error {
		if e.ID == "" {
			_, err := api.CreateDeadline(ctx, e)
			return err
		}
		_, err := api.UpdateDeadline(ctx, e.ID, map[string]any{
			"title": e.Title, "project_id": e.ProjectID, "description": e.Description,
			"deliverable_spec": e.DeliverableSpec, "deadline_at": e.DeadlineAt,
			"start_policy": e.StartPolicy, "buffer_minutes": e.BufferMinutes, "auto_approve": e.AutoApprove,
			"session_id": e.SessionID,
		})
		return err
	}, done)
}

func runEvent(p *nui.Page, busy *bool, action func(context.Context, client.WorkspaceAPI) error, done func()) {
	*busy = true
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		api, err := source(src)
		if err != nil {
			return err
		}
		return action(ctx, api)
	}, func(err error) {
		*busy = false
		if err == nil && done != nil {
			done()
		}
	})
}

// segOf is the segmented control for p: across the width on a phone.
func segOf(p *nui.Page) func(*ui.Context, *string, []nui.Option) ui.Element {
	if p.Phone {
		return kit.SegmentedFull
	}
	return kit.Segmented
}
