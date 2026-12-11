// Package schedule renders the weekly calendar and manages deadline events.
package schedule

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "schedule", Title: "Schedule", View: view})
}

type state struct {
	week     time.Time
	focused  string
	edit     *editor
	deleting bool
	busy     bool
}

func monday(t time.Time) time.Time {
	t = t.Local()
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
}

func view(c *ui.Context, p *nui.Page) {
	root := ui.Column(c).Gap(12)
	st := ui.Local(root, "calendar", func() state { return state{week: monday(time.Now())} })
	w := p.Workspace()
	root.Children(func() {
		if w == nil {
			nui.Loading(c)
			return
		}
		id := p.Query("event")
		if id != st.focused {
			st.focused, st.edit, st.deleting = id, nil, false
			if i := eventIndex(w, id); i >= 0 && !w.Events[i].DeadlineAt.IsZero() {
				st.week = monday(w.Events[i].DeadlineAt)
			}
		}
		if p.Query("new") == "1" {
			st.edit = newEditor(client.Event{StartPolicy: "when_quota", DeadlineAt: time.Now().Add(4 * time.Hour)})
			p.Replace("/schedule")
		}
		header(c, p, st)
		calendar(c, p, w, st.week)
		switch {
		case st.edit != nil:
			editModal(c.Key("event-editor"), p, w, st)
		case id != "":
			detail(c.Key("event-detail"), p, w, st, id)
		}
	})
}

func eventIndex(w *client.Workspace, id string) int {
	if id == "" {
		return -1
	}
	return slices.IndexFunc(w.Events, func(e client.Event) bool { return e.ID == id })
}

func header(c *ui.Context, p *nui.Page, st *state) {
	if p.Phone {
		nui.PhoneTitle(c, p, nui.T("Schedule"))
	} else {
		nui.PageHead(c, nui.T("Schedule"), "", nil)
	}
	ui.Row(c).Wrap().Gap(6).Children(func() {
		if button(c, nui.T("Prev week")).Clicked() {
			st.week = st.week.AddDate(0, 0, -7)
		}
		if button(c, nui.T("Today")).Clicked() {
			st.week = monday(time.Now())
		}
		if button(c, nui.T("Next week")).Clicked() {
			st.week = st.week.AddDate(0, 0, 7)
		}
		ui.Text(c, st.week.Format("Jan 02")+" – "+st.week.AddDate(0, 0, 6).Format("Jan 02, 2006")).
			TextColor(nui.Tok(c).Text).FontSize(nui.FSSm)
	})
	ui.Row(c).Wrap().Gap(6).Children(func() {
		if nui.Btn(c, nui.T("New event"), "plus", nui.BtnPrimary, nui.BtnSm).Clicked() {
			st.edit = newEditor(client.Event{StartPolicy: "when_quota", DeadlineAt: time.Now().Add(4 * time.Hour)})
		}
		if button(c, nui.T("Rules")).Clicked() {
			p.Go("/rules")
		}
	})
}

type entry struct {
	id, title, status string
	at                time.Time
	workflow          bool
}

func calendar(c *ui.Context, p *nui.Page, w *client.Workspace, week time.Time) {
	entries := make(map[string][]entry)
	add := func(e entry) {
		if e.at.Before(week) || !e.at.Before(week.AddDate(0, 0, 7)) {
			return
		}
		date := e.at.Local().Format(time.DateOnly)
		entries[date] = append(entries[date], e)
	}
	for _, event := range w.Events {
		add(entry{id: event.ID, title: event.Title, status: event.Status, at: event.DeadlineAt})
	}
	for _, rule := range w.Workflows {
		if !rule.Disabled && !rule.Paused {
			add(entry{id: rule.ID, title: rule.Title, at: rule.NextRun, workflow: true})
		}
	}
	grid := ui.Row(c).Gap(6)
	if p.Phone {
		grid = ui.Column(c).Gap(6)
	}
	grid.Children(func() {
		for i := range 7 {
			day := week.AddDate(0, 0, i)
			date := day.Format(time.DateOnly)
			card := nui.Card(c.Key(date)).Padding(8).Gap(5).MinWidth(0)
			if !p.Phone {
				card.Width(0).Grow(1).MinHeight(100)
			}
			card.Children(func() {
				k := nui.Tok(c)
				color := k.Text
				if date == time.Now().Format(time.DateOnly) {
					color = k.Accent
				}
				ui.Text(c, nui.T(day.Format("Mon"))+" "+day.Format("02")).Bold().TextColor(color)
				items := entries[date]
				slices.SortStableFunc(items, func(a, b entry) int { return a.at.Compare(b.at) })
				for _, item := range items {
					calendarEntry(c, p, item)
				}
			})
		}
	})
}

func calendarEntry(c *ui.Context, p *nui.Page, item entry) {
	label := item.at.Local().Format("15:04") + " " + item.title
	route := "/schedule?event=" + url.QueryEscape(item.id)
	key := "event:" + item.id
	if item.workflow {
		label = nui.T("Scheduled") + " · " + label
		route, key = "/rules", "rule:"+item.id
	}
	k := nui.Tok(c)
	row := ui.ButtonBase(c.Key(key)).Label(label).Tooltip(label).Radius(nui.RBtn).MinHeight(28)
	row.Children(func() {
		ui.Column(c).Gap(2).MinWidth(0).Children(func() {
			ui.Row(c).Gap(4).Children(func() {
				if item.workflow {
					nui.Icon(c, "schedule", 12).TextColor(k.Text2)
				} else {
					nui.StatusDot(c, dotStatus(item.status), 7)
				}
				ui.Text(c, item.at.Local().Format("15:04")).TextColor(k.Text2).FontSize(nui.FSXs)
			})
			ui.Text(c, item.title).TextColor(k.Text).FontSize(nui.FSSm)
		})
	})
	if row.Clicked() {
		p.Go(route)
	}
}

func dotStatus(status string) client.Status {
	switch status {
	case "running":
		return client.StatusRunning
	case "review":
		return client.StatusWaiting
	case "at_risk":
		return client.StatusError
	case "done":
		return client.StatusDone
	default:
		return client.StatusIdle
	}
}

func statusText(status string) string {
	switch status {
	case "running":
		return nui.T("Running")
	case "review":
		return nui.T("In review")
	case "at_risk":
		return nui.T("At risk")
	case "done":
		return nui.T("Done")
	default:
		return nui.T("Pending")
	}
}

func detail(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, id string) {
	i := eventIndex(w, id)
	open := true
	if i < 0 {
		nui.Modal(c, &open, nui.T("Event unavailable"), 440, func() {
			nui.ErrorText(c, nui.T("This event could not be found."))
		}, nil)
	} else if st.deleting {
		confirmDelete(c, p, st, w.Events[i])
	} else {
		eventDetail(c, p, w, st, w.Events[i], &open)
	}
	if !open {
		st.deleting = false
		p.Replace("/schedule")
	}
}

func eventDetail(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, e client.Event, open *bool) {
	nui.Modal(c, open, e.Title, 540, func() {
		ui.Row(c).Gap(6).Children(func() {
			nui.StatusDot(c, dotStatus(e.Status), 8)
			ui.Text(c, statusText(e.Status)).TextColor(nui.Tok(c).Text).Bold()
		})
		project := e.ProjectID
		for _, item := range w.Projects {
			if item.ID == e.ProjectID {
				project = cmp.Or(item.Name, item.ID)
				break
			}
		}
		detailField(c, nui.T("Project"), cmp.Or(project, nui.T("No project")))
		detailField(c, nui.T("Deadline"), nui.FullTime(e.DeadlineAt))
		detailField(c, nui.T("Planned start"), nui.FullTime(e.PlannedStart))
		detailField(c, nui.T("Buffer minutes"), strconv.Itoa(e.BufferMinutes))
		detailField(c, nui.T("Description"), e.Description)
		detailField(c, nui.T("Deliverable spec"), e.DeliverableSpec)
		if e.Status == "at_risk" {
			detailField(c, nui.T("Risk reason"), e.RiskReason)
		}
		if e.TaskID != "" && button(c, nui.T("Open task")).Clicked() {
			p.Go("/board?task=" + url.QueryEscape(e.TaskID))
		}
		for _, item := range w.Deliverables {
			if item.EventID == e.ID && !item.Hidden && button(c.Key(item.ID), item.Title).Clicked() {
				p.Go("/deliverables/" + url.PathEscape(item.ID))
			}
		}
		ui.Row(c).Wrap().Gap(5).Children(func() {
			if button(c, nui.T("Edit")).Disabled(st.busy).Clicked() {
				st.edit = newEditor(e)
			}
			if e.Status != "done" && button(c, nui.T("Mark done")).Disabled(st.busy).Clicked() {
				run(p, &st.busy, func(ctx context.Context, api client.WorkspaceAPI) error {
					_, err := api.UpdateEvent(ctx, e.ID, map[string]any{"status": "done"})
					return err
				}, nil)
			}
			if nui.Btn(c, nui.T("Delete"), "", nui.BtnDanger, nui.BtnSm).Disabled(st.busy).Clicked() {
				st.deleting = true
			}
		})
	}, func() {
		ui.Spacer(c)
		if button(c, nui.T("Close")).Clicked() {
			*open = false
		}
	})
}

func detailField(c *ui.Context, label, text string) {
	if text == "" {
		return
	}
	ui.Text(c, label).TextColor(nui.Tok(c).Text2).FontSize(nui.FSXs).Bold()
	ui.Text(c, text).TextColor(nui.Tok(c).Text).Selectable()
}

func confirmDelete(c *ui.Context, p *nui.Page, st *state, e client.Event) {
	open := true
	nui.Modal(c, &open, nui.T("Delete event?"), 440, func() {
		ui.Text(c, e.Title).TextColor(nui.Tok(c).Text)
	}, func() {
		ui.Spacer(c)
		if button(c, nui.T("Cancel")).Clicked() {
			open = false
		}
		if nui.Btn(c, nui.T("Delete event"), "", nui.BtnDanger, nui.BtnSm).Disabled(st.busy).Clicked() {
			run(p, &st.busy, func(ctx context.Context, api client.WorkspaceAPI) error {
				return api.DeleteEvent(ctx, e.ID)
			}, func() {
				if p.Router.Path() == "/schedule?event="+url.QueryEscape(e.ID) {
					p.Replace("/schedule")
				}
			})
		}
	})
	if !open {
		st.deleting = false
	}
}

func button(c *ui.Context, label string) ui.Element {
	return nui.Btn(c, label, "", nui.BtnDefault, nui.BtnSm).MinWidth(0)
}

func run(p *nui.Page, busy *bool, action func(context.Context, client.WorkspaceAPI) error, done func()) {
	*busy = true
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return action(ctx, api)
	}, func(err error) {
		*busy = false
		if err == nil && done != nil {
			done()
		}
	})
}
