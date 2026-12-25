package plan

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// eventEditor is an event's form: the event, and its times as typed.
type eventEditor struct {
	event            client.Deadline
	deadline, buffer string
	zone             string // what the deadline is typed in: 我的时区
	who              target
}

func newEventEditor(w *client.Workspace, e client.Deadline) eventEditor {
	out := eventEditor{event: e, buffer: strconv.Itoa(e.BufferMinutes), zone: client.ZoneOr(w, ""), who: newTarget(w, e.SessionID)}
	if !e.DeadlineAt.IsZero() {
		out.deadline = e.DeadlineAt.In(nui.ZoneLoc(out.zone)).Format(whenDT)
	}
	out.takeProject()
	return out
}

// takeProject: an agent that is there brings its own project.
func (e *eventEditor) takeProject() {
	if e.who.to == toExisting && e.who.project != "" {
		e.event.ProjectID = e.who.project
	}
}

// read is the event the form asks for, or what is wrong with it.
func (e eventEditor) read(title string) (client.Deadline, string) {
	out := e.event
	out.Title = strings.TrimSpace(title)
	if out.Title == "" {
		return out, nui.T("Enter an event title.")
	}
	deadline, err := time.ParseInLocation(whenDT, strings.TrimSpace(e.deadline), nui.ZoneLoc(e.zone))
	if err != nil {
		return out, nui.T("Enter a deadline as YYYY-MM-DD HH:MM.")
	}
	buffer, err := strconv.Atoi(strings.TrimSpace(e.buffer))
	if err != nil || buffer < 0 {
		return out, nui.T("Enter a non-negative buffer in minutes.")
	}
	out.DeadlineAt, out.BufferMinutes = deadline, buffer
	if e.who.to == toExisting && out.SessionID == "" {
		return out, nui.T("Choose the agent it goes to.")
	}
	return out, ""
}

// eventForm is an event being made or edited; title is its title (a new
// plan's one sentence).
type eventForm struct {
	p     *page
	title *ui.Signal[string]
	d     draft[eventEditor]
	err   *ui.Signal[string]
	busy  *ui.Signal[bool]
}

func (p *page) eventForm(e eventEditor, title *ui.Signal[string]) *eventForm {
	return &eventForm{p: p, title: title, d: newDraft(e), err: ui.NewSignal(""), busy: ui.NewSignal(false)}
}

func (f *eventForm) save(done func()) {
	e, wrong := f.d.Peek().read(f.title.Peek())
	f.err.Set(wrong)
	if wrong != "" {
		return
	}
	f.run(func(ctx context.Context, api client.WorkspaceAPI) error {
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

// run runs an action on the event; done runs once it went through.
func (f *eventForm) run(act func(context.Context, client.WorkspaceAPI) error, done func()) {
	if f.busy.Peek() {
		return
	}
	f.busy.Set(true)
	f.p.App.DoErr(func(ctx context.Context, src client.Source) error {
		api, err := source(src)
		if err != nil {
			return err
		}
		return act(ctx, api)
	}, func(err error) {
		f.busy.Set(false)
		if err == nil {
			done()
		}
	})
}

// fields are an event's: who does it, its deadline, its project, when to
// start and how much before.
func (f *eventForm) fields() {
	d, p := f.d, f.p
	p.whoFields(func() who { e := d.Get(); return who{e.who, e.event.SessionID} }, func(x who) {
		d.edit(func(e *eventEditor) {
			e.who, e.event.SessionID = x.target, x.session
			e.takeProject()
		})
	}, f.busy.Get)
	nui.FieldRow(nui.T("Deadline"), func() {
		nui.TextBox(d.text(func(e *eventEditor) *string { return &e.deadline }), "YYYY-MM-DD HH:MM").Style(s.Font(nui.Mono), s.Width(160)).Disabled(f.busy)
		nui.ShownLine(func() string {
			e := d.Get()
			t, err := time.ParseInLocation(whenDT, strings.TrimSpace(e.deadline), nui.ZoneLoc(e.zone))
			if err != nil {
				return ""
			}
			if here := nui.ZoneHere(t, e.zone); here != "" {
				return client.ZoneLabel(e.zone, nui.Lang() == "zh") + here
			}
			return ""
		}, nil, s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3))
	})
	nui.FieldRow("", func() {
		preset := func(label string, at func(now time.Time) time.Time) {
			nui.Btn(label, "", nui.BtnDefault, nui.BtnXs).Disabled(f.busy).OnClick(func() {
				d.edit(func(e *eventEditor) { e.deadline = at(time.Now().In(nui.ZoneLoc(e.zone))).Format(whenDT) })
			})
		}
		preset(nui.T("+4h"), func(now time.Time) time.Time { return now.Add(4 * time.Hour) })
		preset(nui.T("Tomorrow 14:00"), func(now time.Time) time.Time {
			return time.Date(now.Year(), now.Month(), now.Day()+1, 14, 0, 0, 0, now.Location())
		})
		preset(nui.T("Friday 18:00"), friday)
	})
	// One 项目 only: an agent that is there brings its own (picked above
	// under 交给谁); a new agent's is chosen here.
	ui.Show(func() bool { return d.Get().who.to == toNew }, func() {
		nui.FieldRow(nui.T("Project"), func() {
			nui.Dropdown(func() string { return d.Get().event.ProjectID }, func() []nui.Option {
				id := d.Get().event.ProjectID
				opts := nui.Opts("", nui.T("No project"))
				for _, pr := range p.Workspace().Projects {
					if !pr.NoNewWork() || pr.ID == id {
						opts = append(opts, nui.Option{Value: pr.ID, Label: cmp.Or(pr.Name, pr.ID)})
					}
				}
				if !slices.ContainsFunc(opts, func(o nui.Option) bool { return o.Value == id }) {
					opts = append(opts, nui.Option{Value: id, Label: id})
				}
				return opts
			}, nui.DropdownOpts{}, func(v string) { d.edit(func(e *eventEditor) { e.event.ProjectID = v }) }).Disabled(f.busy)
		})
	})
	nui.FieldRow(nui.T("Start"), func() {
		nui.Dropdown(func() string { return d.Get().event.StartPolicy }, nui.Opts("now", nui.T("Now"), "when_quota", nui.T("When quota is available"),
			"before_deadline", nui.T("Before deadline")), nui.DropdownOpts{}, func(v string) { d.edit(func(e *eventEditor) { e.event.StartPolicy = v }) }).Disabled(f.busy)
	})
	nui.FieldRow(nui.T("Buffer minutes"), func() {
		nui.TextBox(d.text(func(e *eventEditor) *string { return &e.buffer }), "60").Style(s.Width(72)).Disabled(f.busy)
	})
	nui.TextAreaBox(d.text(func(e *eventEditor) *string { return &e.event.Description }), nui.T("Description")).Lines(2, 5).Disabled(f.busy)
	nui.TextAreaBox(d.text(func(e *eventEditor) *string { return &e.event.DeliverableSpec }), nui.T("Deliverable spec")).Lines(2, 5).Disabled(f.busy)
	nui.FieldRow("", func() {
		nui.CheckRow(func() bool { return d.Get().event.AutoApprove }, nui.T("Auto-approve"), func(on bool) { d.edit(func(e *eventEditor) { e.event.AutoApprove = on }) })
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

// eventStatus is an existing event's state and what it links to; leave
// runs before a link is followed.
func (p *page) eventStatus(e client.Deadline, leave func()) {
	w, k := p.now(), nui.Tok()
	link := func(label, path string) {
		nui.Btn(label, "", nui.BtnGhost, nui.BtnXs).OnClick(func() { leave(); p.Go(path) })
	}
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		kit.Pill(statusWord(e.Status), statusState(e.Status))
		if e.TaskID != "" {
			link(nui.T("Open task"), "/board?task="+url.QueryEscape(e.TaskID))
		}
		for _, d := range w.Deliverables {
			if d.EventID == e.ID && !d.Hidden {
				link(d.Title, "/deliverables/"+url.PathEscape(d.ID))
			}
		}
	})
	red := func(text string) { ui.Text(text).Style(s.FontSize(nui.FSXs), s.TextColor(k.RedFG)) }
	if e.Status == "at_risk" && e.RiskReason != "" {
		red(e.RiskReason)
	}
	if e.Status == "failed" && e.Error != "" {
		red(e.Error)
	}
	targetLine(w, e.SessionID)
}

// eventRead is an event for a device that may not change it.
func eventRead(w *client.Workspace, e client.Deadline) {
	field := func(label, text string) {
		if text != "" {
			nui.FieldRow(label, func() { ui.Text(text).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text)).Selectable() })
		}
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
	case "at_risk":
		return kit.Err
	case "done", "review": // review: 0.0.22's done, waiting for a look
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
	case "at_risk":
		return nui.T("At risk")
	case "done", "review":
		return nui.T("Done")
	case "failed":
		return nui.T("Failed")
	}
	return nui.T("Pending")
}
