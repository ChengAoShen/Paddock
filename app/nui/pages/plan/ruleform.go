package plan

import (
	"context"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// ruleForm is a rule being made or edited: what it does (say, a new plan's
// one sentence), and the editor's values.
type ruleForm struct {
	p     *page
	say   *ui.Signal[string]
	d     draft[editor]
	tried *ui.Signal[bool]   // Save was pressed: what is missing shows, and goes as it is filled in
	err   *ui.Signal[string] // the Hub's answer
	busy  bool
}

func (p *page) ruleForm(e editor, say *ui.Signal[string]) *ruleForm {
	return &ruleForm{p: p, say: say, d: newDraft(e), tried: ui.NewSignal(false), err: ui.NewSignal("")}
}

// rule is the form's rule, whole even where something is missing, and the
// first thing missing.
func (f *ruleForm) rule() (client.AutoRule, problem) {
	e := f.d.Get()
	e.r.What.Text = f.say.Get()
	return e.rule()
}

// wrong is what the drawer says is wrong with it, "" for nothing.
func (f *ruleForm) wrong() string {
	if e := f.err.Get(); e != "" {
		return e
	}
	if _, missing := f.rule(); f.tried.Get() {
		return missing.msg
	}
	return ""
}

func (f *ruleForm) save(done func()) {
	r, missing := f.rule()
	f.tried.Set(true)
	f.err.Set("")
	if missing.msg != "" || f.busy {
		return
	}
	f.busy = true
	var err error
	f.p.App.Do(func(ctx context.Context, src client.Source) error {
		x, er := source(src)
		if er == nil {
			_, er = x.SaveAutoRule(ctx, r)
		}
		err = er
		return nil // said in the drawer
	}, func() {
		f.busy = false
		if err != nil {
			f.err.Set(nui.ErrText(err))
			return
		}
		done()
		f.p.App.Reload(rulesKey)
		f.p.App.Reload(runsKey)
	})
}

// fields are the form's under the sentence of what to do: what starts it,
// who does it and what, then the rule in words (it is only to read).
func (f *ruleForm) fields() {
	f.trigger()
	f.p.whoFields(func() who { e := f.d.Get(); return who{e.who, e.r.Where.Place} }, func(x who) { f.d.edit(func(e *editor) { e.setWho(x) }) }, never)
	place := func() bool { return f.d.Get().who.to == toExisting }
	nui.FieldRow(nui.T("What it does"), func() {
		nui.Dropdown(func() string { return f.d.Get().r.What.Do }, func() []nui.Option {
			dos := nui.Opts(client.DoTask, nui.T("Start a task"), client.DoGoal, nui.T("Set the goal"))
			if place() {
				dos = append(dos, nui.Opts(client.DoHandoff, nui.T("Hand over the result"), client.DoReview, nui.T("Review"))...)
			}
			return dos
		}, nui.DropdownOpts{}, func(v string) { f.d.edit(func(e *editor) { e.r.What.Do = v }) }).Label(nui.T("What it does"))
	})
	ui.Show(place, func() {
		ui.Show(func() bool { return f.d.Get().r.What.Do == client.DoReview }, f.review)
	}, f.newTeam)
	kit.Well(ui.Column().Style(s.Padding(10, 12)), nui.RBtn).Children(func() {
		sentence(func() []part { r, _ := f.rule(); return sentenceParts(f.p.Workspace(), r) })
	})
}

func never() bool { return false }

// trigger is what starts the rule: one of the clock's, or one of what
// happens, then the fields it needs. A trigger this editor does not know
// (a newer Hub's) is shown and kept.
func (f *ruleForm) trigger() {
	kind := func() string { return kindOf(f.d.Get().trigger()) }
	nui.FieldRow(nui.T("Trigger"), func() {
		ui.Show(func() bool { return kind() == "" }, func() {
			ui.Text(WhenText(f.p.Workspace(), f.d.Peek().r.When)).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text))
		}, func() {
			nui.Dropdown(func() string { return f.d.Get().trigger() }, func() []nui.Option { return triggerOptions(kind() == kindTime) },
				nui.DropdownOpts{}, func(v string) { f.d.edit(func(e *editor) { e.setTrigger(v) }) }).Label(nui.T("Trigger"))
		})
	})
	type shape struct {
		trigger string
		follow  bool
	}
	ui.DynamicOn(func() shape { e := f.d.Get(); return shape{e.trigger(), e.follow} }, func(x shape) { f.whenFields(x.trigger, x.follow) })
}

// startSeg is whether the clock starts it or something that happens.
func (p *page) startSeg(clock func() bool, set func(clock bool)) {
	nui.SectLabel(nui.T("What starts it"))
	p.seg()(func() string {
		if clock() {
			return kindTime
		}
		return "event"
	}, nui.Opts(kindTime, nui.T("At a time"), "event", nui.T("When something happens")), func(v string) { set(v == kindTime) })
}

// clock: the clock starts the rule. setClock takes the first trigger of
// the other kind.
func (f *ruleForm) clock() bool { return kindOf(f.d.Get().trigger()) == kindTime }

func (f *ruleForm) setClock(on bool) {
	if on == ui.Untrack(f.clock) {
		return
	}
	f.d.edit(func(e *editor) {
		if on {
			e.setTrigger("daily")
		} else {
			e.setTrigger("git")
		}
	})
}

// triggerOptions are the clock's triggers, or those of what happens, each
// with its kind.
func triggerOptions(clock bool) []nui.Option {
	var out []nui.Option
	for _, g := range triggerGroups() {
		if (g.kind == kindTime) != clock {
			continue
		}
		for _, o := range translated(g.triggers) {
			if !clock {
				o.Hint = nui.T(g.label)
			}
			out = append(out, o)
		}
	}
	return out
}

func translated(opts []nui.Option) []nui.Option {
	out := make([]nui.Option, len(opts))
	for i, o := range opts {
		o.Label = nui.T(o.Label)
		out[i] = o
	}
	return out
}

// days are the week's days as cron counts them, Monday first.
func days() []nui.Option {
	return translated(nui.Opts("1", "Monday", "2", "Tuesday", "3", "Wednesday", "4", "Thursday", "5", "Friday", "6", "Saturday", "0", "Sunday"))
}

// mono is a one-line field of the form in the code font.
func (f *ruleForm) mono(part func(e *editor) *string, placeholder string, look ...s.Attr) ui.Element {
	return nui.TextBox(f.d.text(part), placeholder).Style(append([]s.Attr{s.Font(nui.Mono)}, look...)...)
}

func (f *ruleForm) check(label string, on func(e *editor) *bool) {
	nui.CheckRow(func() bool { e := f.d.Get(); return *on(&e) }, label, func(v bool) { f.d.edit(func(e *editor) { *on(e) = v }) })
}

// wide is a field as wide as its row.
var wide = s.Of(s.Grow(1), s.MinWidth(0))

// whenFields are the chosen trigger's fields.
func (f *ruleForm) whenFields(trigger string, follow bool) {
	k := nui.Tok()
	d, p := f.d, f.p
	word := func(text string) { ui.Text(text).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text)) }
	followed := func(e *editor) *bool { return &e.follow }
	branch := func(e *editor) *string { return &e.branch }
	switch trigger {
	case "daily", "weekdays", "weekly", "hours", "raw":
		at := nui.T("At")
		if trigger == "raw" {
			at = nui.T("Cron expression")
		}
		nui.FieldRow(at, func() {
			switch trigger {
			case "hours":
				nui.TextBox(d.text(func(e *editor) *string { return &e.hours }), "6").Style(s.Width(64))
				word(nui.T("hours"))
			case "raw":
				f.mono(func(e *editor) *string { return &e.raw }, "0 9 * * 1-5", s.Width(200)).Tooltip(nui.T("minute hour day month weekday"))
			default:
				if trigger == "weekly" {
					nui.Dropdown(func() string { return d.Get().day }, days(), nui.DropdownOpts{}, func(v string) { d.edit(func(e *editor) { e.day = v }) })
				}
				nui.TimeBox(func() time.Time { return d.Get().at }, nui.T("At"), func(t time.Time) { d.edit(func(e *editor) { e.at = t }) })
			}
			nui.ShownLine(func() string { return cronErr(d.Get().cron()) }, nil, s.FontSize(nui.FSXs), s.TextColor(k.RedFG))
			nui.ShownLine(func() string {
				e := d.Get()
				if cronErr(e.cron()) != "" {
					return ""
				}
				if t := nui.CronNext(e.cron(), e.zone, time.Now()); !t.IsZero() {
					return nui.T("Next {0}", nui.RunTime(t, true))
				}
				return ""
			}, nil, s.FontSize(nui.FSXs), s.TextColor(k.Text3))
		})
		f.zoneRow()
	case "deadline":
		f.zoneRow()
		nui.FieldRow(nui.T("Schedule event"), func() {
			nui.Dropdown(func() string { return d.Get().eventID }, func() []nui.Option {
				opts := []nui.Option{{Value: "", Label: nui.T("None")}}
				for _, ev := range p.Workspace().Events {
					if !ev.DeadlineAt.IsZero() {
						opts = append(opts, nui.Option{Value: ev.ID, Label: ev.Title, Hint: nui.FullTime(ev.DeadlineAt)})
					}
				}
				return opts
			}, nui.DropdownOpts{Placeholder: nui.T("A deleted event")}, func(id string) {
				i := eventIndex(p.now(), id)
				d.edit(func(e *editor) {
					e.eventID = id
					if i >= 0 {
						ev := p.now().Events[i]
						e.deadline = ev.DeadlineAt.In(nui.ZoneLoc(e.zone)).Format(whenDT)
						if ev.BufferMinutes > 0 {
							e.buffer = strconv.Itoa(ev.BufferMinutes)
						}
					}
				})
			})
			nui.ShownLine(func() string {
				if id := d.Get().eventID; id != "" && eventIndex(p.Workspace(), id) < 0 {
					return nui.T("Its schedule event was deleted")
				}
				return ""
			}, nil, s.FontSize(nui.FSXs), s.TextColor(k.RedFG))
		})
		nui.FieldRow(nui.T("Deadline"), func() {
			f.mono(func(e *editor) *string { return &e.deadline }, "2026-12-20 18:00", s.Width(160))
			nui.TextBox(d.text(func(e *editor) *string { return &e.buffer }), "60").Style(s.Width(56))
			word(nui.T("minutes before, start"))
		})
	case "git":
		nui.FieldRow(nui.T("Branch"), func() { f.mono(branch, nui.T("The current branch"), s.Width(240)) })
	case "pr_opened":
		nui.FieldRow("", func() { f.check(nui.T("Keep at it until it is merged"), followed) })
		if follow {
			nui.FieldRow(nui.T("Pull request"), func() {
				f.mono(func(e *editor) *string { return &e.pr }, "https://github.com/org/repo/pull/123", wide)
			})
		}
	case "ci_failed":
		nui.FieldRow(nui.T("Branch"), func() {
			ph := nui.T("Any branch")
			if follow {
				ph = "main"
			}
			f.mono(branch, ph, s.Width(240))
			f.check(nui.T("Keep at it until it passes"), followed)
		})
	case "files":
		nui.FieldRow(nui.T("Paths"), func() {
			f.mono(func(e *editor) *string { return &e.patterns }, "src/**/*.go docs/*.md", wide).Tooltip(nui.T("Globs, separated by spaces; ** spans folders. Empty: any file."))
		})
	case "watch_deploy":
		nui.FieldRow(nui.T("Check"), func() {
			f.mono(func(e *editor) *string { return &e.command }, "curl -fsS https://example.com/health", wide).
				Tooltip(nui.T("A command run in the folder; the deploy is done when it exits 0."))
		})
	case "webhook":
		if r := d.Peek().r; r.ID != "" && r.When.Token != "" {
			nui.FieldRow(nui.T("Address"), func() {
				ui.Text("POST /v1/hooks/"+r.ID+"?token="+r.When.Token).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(k.Text2)).Selectable()
			})
		}
	case "done":
		nui.FieldRow(nui.T("Agent"), func() {
			nui.Dropdown(func() string { return d.Get().r.When.Place }, func() []nui.Option {
				return agentOptions(p.Workspace(), func(client.Agent) bool { return true })
			}, nui.DropdownOpts{Placeholder: nui.T("Choose an agent")}, func(v string) { d.edit(func(e *editor) { e.r.When.Place = v }) }).
				Tooltip(nui.T("Counts when a turn a person or a rule started ends, or the agent reports; work that goes round the same rules 3 times stops."))
		})
	case "idle_quota":
		nui.FieldRow(nui.T("Subscription"), func() {
			nui.TextBox(d.text(func(e *editor) *string { return &e.provider }), nui.T("Any")).Style(s.Width(200)).
				Tooltip(nui.T("When a subscription resets within a few hours with much of its quota unused"))
		})
	}
}

// zoneRow is a rule's time zone: 我的时区 by default, its own after.
func (f *ruleForm) zoneRow() {
	my := client.ZoneOr(f.p.now(), "")
	zone := func() string { return f.d.Get().zone }
	nui.FieldRow(nui.T("Time zone"), func() {
		nui.ZonePicker(zone, nui.AllZoneOptions(ui.Untrack(zone), my, client.DeviceZone()), 240, func(v string) { f.d.edit(func(e *editor) { e.zone = v }) })
		if f.d.Peek().r.ID == "" {
			ui.Show(func() bool { return zone() == my }, func() { nui.Faint(nui.T("My time zone")) })
		}
	})
}

// newTeam are a new team's fields: its folder, shape, agent and
// permissions.
func (f *ruleForm) newTeam() {
	d, p := f.d, f.p
	nui.FieldRow(nui.T("Folder"), func() {
		nui.Dropdown(func() string { return d.Get().r.Where.Dir }, func() []nui.Option {
			dir := d.Get().r.Where.Dir
			var opts []nui.Option
			for _, pr := range p.Workspace().Projects {
				opts = append(opts, nui.Option{Value: pr.Path, Label: pr.Name, Hint: pr.Path})
				if pr.Path == dir {
					dir = ""
				}
			}
			if dir != "" {
				opts = append(opts, nui.Option{Value: dir, Label: dir})
			}
			return opts
		}, nui.DropdownOpts{Placeholder: nui.T("Choose a folder")}, func(v string) { d.edit(func(e *editor) { e.r.Where.Dir = v }) }).Label(nui.T("Folder"))
		nui.Dropdown(func() string { return d.Get().r.Where.Shape }, func() []nui.Option {
			opts := nui.Opts(client.WorkflowSingle, nui.T("Single agent"), client.WorkflowLeadWorkers, nui.T("Lead + workers"), client.WorkflowVersions, nui.T("Best of versions"))
			switch x := d.Get().r.Where.Shape; x {
			case client.WorkflowSingle, client.WorkflowLeadWorkers, client.WorkflowVersions:
			default:
				opts = append(opts, nui.Option{Value: x, Label: shapeName(x)})
			}
			return opts
		}, nui.DropdownOpts{}, func(v string) { d.edit(func(e *editor) { e.r.Where.Shape = v }) }).Label(nui.T("Shape"))
	})
	nui.FieldRow(nui.T("Agent"), func() {
		nui.Dropdown(func() string { return d.Get().lead }, func() []nui.Option {
			var opts []nui.Option
			for _, pr := range installed(p.Workspace()) {
				opts = append(opts, nui.Option{Value: pr.ID, Label: pr.Name, Logo: pr.Icon})
			}
			return opts
		}, nui.DropdownOpts{}, func(v string) { d.edit(func(e *editor) { e.lead = v }) }).Label(nui.T("Agent"))
		nui.ShownLine(func() string {
			e := d.Get()
			if ms := e.r.Where.Members; len(ms) > 1 && ms[0].Program == e.lead {
				return nui.T("and {0} more", len(ms)-1)
			}
			return ""
		}, nil, s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3))
		ui.Row().Style(s.Width(220)).Children(func() {
			nui.ModePicker(p.App, func() string { return d.Get().lead }, func() string { return d.Get().perm }, nui.ModePickOpts{}, func(v string) { d.edit(func(e *editor) { e.perm = v }) })
		})
	})
}

// review are a review's WHAT and WHO, the review sheet's choices: the
// agent itself (its program's own review command where it has one),
// another agent, or a new reviewer of a program and model.
func (f *ruleForm) review() {
	d, p := f.d, f.p
	nui.FieldRow(nui.T("What"), func() {
		nui.Dropdown(func() string { return d.Get().rvWhat }, nui.Opts(client.ReviewUncommitted, nui.T("Uncommitted changes"), client.ReviewBranch, nui.T("Against a branch"), client.ReviewCommit, nui.T("A commit")),
			nui.DropdownOpts{}, func(v string) { d.edit(func(e *editor) { e.rvWhat = v }) })
	})
	ui.DynamicOn(func() string { return d.Get().rvWhat }, func(what string) {
		switch what {
		case client.ReviewBranch:
			nui.FieldRow(nui.T("Base branch"), func() { f.mono(func(e *editor) *string { return &e.rvBase }, "main", s.Width(240)) })
		case client.ReviewCommit:
			nui.FieldRow(nui.T("Commit"), func() { f.mono(func(e *editor) *string { return &e.rvCommit }, nui.T("Commit"), s.Width(240)) })
		}
	})
	nui.FieldRow(nui.T("Who"), func() {
		nui.Dropdown(func() string { return d.Get().rvWho }, func() []nui.Option {
			place := d.Get().r.Where.Place
			opts := []nui.Option{{Value: whoSelf, Label: nui.T("Itself"), Hint: nui.T("Its own review command, else Paddock's brief")}}
			opts = append(opts, agentOptions(p.Workspace(), func(a client.Agent) bool { return a.ID != place })...)
			return append(opts, nui.Option{Value: whoNew, Label: nui.T("A new reviewer agent…"), Icon: "plus"})
		}, nui.DropdownOpts{}, func(v string) { d.edit(func(e *editor) { e.rvWho = v }) }).
			Tooltip(nui.T("Another agent's findings come back as a review card in the conversation, with Send back."))
	})
	ui.Show(func() bool { return d.Get().rvWho == whoNew }, func() {
		nui.FieldRow("", func() {
			nui.SeatPicker(p.Page, func() nui.Seat { return nui.Seat{Agent: d.Get().rvSeat, Step: true} }, nui.SeatOpts{}, func(ch nui.SeatChange) {
				if ch.Action == nui.SeatWrite {
					d.edit(func(e *editor) {
						e.rvSeat = client.Agent{Program: ch.Program, Model: ch.Model, Status: client.StatusIdle}
					})
				}
			})
		})
	})
}
