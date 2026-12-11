package schedule

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

const dateTime = "2006-01-02 15:04"

type editor struct {
	event            client.Event
	deadline, buffer string
	busy             bool
	err              string
}

func newEditor(event client.Event) *editor {
	return &editor{event: event, deadline: event.DeadlineAt.Local().Format(dateTime), buffer: strconv.Itoa(event.BufferMinutes)}
}

func editModal(c *ui.Context, p *nui.Page, w *client.Workspace, st *state) {
	edit, open := st.edit, true
	title := nui.T("New event")
	if edit.event.ID != "" {
		title = nui.T("Edit event")
	}
	nui.Modal(c, &open, title, 550, func() {
		fields(c, w, edit)
		if edit.err != "" {
			nui.ErrorText(c, edit.err)
		}
	}, func() {
		ui.Spacer(c)
		if button(c, nui.T("Cancel")).Clicked() {
			open = false
		}
		if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Disabled(edit.busy).Clicked() {
			save(p, st, edit)
		}
	})
	if !open {
		st.edit = nil
	}
}

func fields(c *ui.Context, w *client.Workspace, edit *editor) {
	e := &edit.event
	nui.TextBox(c.Key("title"), &e.Title, nui.T("Title")).Disabled(edit.busy)
	options := nui.Opts("", nui.T("No project"))
	for _, project := range w.Projects {
		if !project.NoNewWork() || project.ID == e.ProjectID {
			options = append(options, nui.Option{Value: project.ID, Label: cmp.Or(project.Name, project.ID)})
		}
	}
	if !slices.ContainsFunc(options, func(option nui.Option) bool { return option.Value == e.ProjectID }) {
		options = append(options, nui.Option{Value: e.ProjectID, Label: e.ProjectID})
	}
	nui.FieldRow(c, nui.T("Project"), func() {
		nui.Dropdown(c, &e.ProjectID, options, nui.DropdownOpts{}).Disabled(edit.busy)
	})
	nui.TextAreaBox(c.Key("description"), &e.Description, nui.T("Description")).Lines(2, 5).Disabled(edit.busy)
	nui.TextAreaBox(c.Key("spec"), &e.DeliverableSpec, nui.T("Deliverable spec")).Lines(2, 5).Disabled(edit.busy)
	nui.FieldRow(c, nui.T("Deadline"), func() {
		nui.TextBox(c, &edit.deadline, "YYYY-MM-DD HH:MM").Disabled(edit.busy)
	})
	ui.Row(c).Wrap().Gap(5).Children(func() {
		now := time.Now()
		tomorrow := now.AddDate(0, 0, 1)
		for _, preset := range []struct {
			label string
			value time.Time
		}{
			{nui.T("+4h"), now.Add(4 * time.Hour)},
			{nui.T("Tomorrow 14:00"), time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 14, 0, 0, 0, tomorrow.Location())},
			{nui.T("+3d"), now.AddDate(0, 0, 3)},
		} {
			if button(c.Key(preset.label), preset.label).Disabled(edit.busy).Clicked() {
				edit.deadline = preset.value.Format(dateTime)
			}
		}
	})
	nui.FieldRow(c, nui.T("Start policy"), func() {
		nui.Dropdown(c, &e.StartPolicy, nui.Opts("now", nui.T("Now"), "when_quota", nui.T("When quota is available"),
			"before_deadline", nui.T("Before deadline")), nui.DropdownOpts{}).Disabled(edit.busy)
	})
	nui.FieldRow(c, nui.T("Buffer minutes"), func() {
		nui.TextBox(c, &edit.buffer, nui.T("Buffer minutes")).Disabled(edit.busy)
	})
	nui.FieldRow(c, nui.T("Auto-approve"), func() {
		nui.CheckBox(c, &e.AutoApprove, nui.T("Auto-approve")).Disabled(edit.busy)
	})
}

func save(p *nui.Page, st *state, edit *editor) {
	e := edit.event
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" {
		edit.err = nui.T("Enter an event title.")
		return
	}
	deadline, err := time.ParseInLocation(dateTime, strings.TrimSpace(edit.deadline), time.Local)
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
	edit.err = ""
	run(p, &edit.busy, func(ctx context.Context, api client.WorkspaceAPI) error {
		if e.ID == "" {
			_, err := api.CreateEvent(ctx, e)
			return err
		}
		_, err := api.UpdateEvent(ctx, e.ID, map[string]any{
			"title": e.Title, "project_id": e.ProjectID, "description": e.Description,
			"deliverable_spec": e.DeliverableSpec, "deadline_at": e.DeadlineAt,
			"start_policy": e.StartPolicy, "buffer_minutes": e.BufferMinutes, "auto_approve": e.AutoApprove,
		})
		return err
	}, func() {
		if st.edit == edit {
			st.edit = nil
			st.week = monday(deadline)
			if e.ID != "" {
				p.Replace("/schedule")
			}
		}
	})
}
