package home

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

type widget struct {
	kind, size string
}

func widgetKinds() []string { return []string{"running", "deliverables", "projects"} }

func widgetTitle(kind string) string {
	switch kind {
	case "running":
		return nui.T("Running")
	case "deliverables":
		return nui.T("New deliverables")
	default:
		return nui.T("Projects")
	}
}

func widgetLayout(a *nui.App) []widget {
	values := a.Settings().HomeWidgets
	if values == "" {
		widgets := []widget{}
		for _, kind := range widgetKinds() {
			widgets = append(widgets, widget{kind, "medium"})
		}
		return widgets
	}
	layout := []widget{}
	seen := map[string]bool{}
	for _, v := range strings.Split(values, ",") {
		kind, size, _ := strings.Cut(v, ":")
		if seen[kind] || !slices.Contains(widgetKinds(), kind) || len(layout) == 8 {
			continue
		}
		if size != "small" && size != "large" {
			size = "medium"
		}
		seen[kind] = true
		layout = append(layout, widget{kind, size})
	}
	return layout
}

func saveLayout(a *nui.App, layout []widget) {
	values := make([]string, 0, len(layout))
	for _, w := range layout {
		values = append(values, w.kind+":"+w.size)
	}
	setting := strings.Join(values, ",")
	if setting == "" {
		setting = "none"
	}
	a.SaveSettings(func(s *nui.Settings) { s.HomeWidgets = setting })
}

func widgets(c *ui.Context, p *nui.Page, w *client.Workspace, st *state) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(12).Children(func() {
		for _, widget := range widgetLayout(p.App) {
			ctx := c.Key(widget.kind)
			nui.Card(ctx).Padding(12).Gap(6).Children(func() {
				heading(c, widgetTitle(widget.kind))
				limit := 5
				switch widget.size {
				case "small":
					limit = 2
				case "large":
					limit = 10
				}
				switch widget.kind {
				case "running":
					running(c, p, w, limit)
				case "deliverables":
					deliverables(c, p, w, limit)
				case "projects":
					projects(c, p, w, st, limit)
				}
			})
		}
		if nui.Btn(c, nui.T("Customize"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			st.customize = true
		}
	})
}

func customize(c *ui.Context, p *nui.Page, open *bool) {
	layout := widgetLayout(p.App)
	nui.Modal(c, open, nui.T("Customize Overview"), 490, func() {
		for i, w := range layout {
			ui.Column(c.Key(w.kind)).Gap(4).Children(func() {
				muted(c, widgetTitle(w.kind))
				size := w.size
				if nui.Seg(c, &size, nui.Opts("small", nui.T("Small"), "medium", nui.T("Medium"), "large", nui.T("Large"))).Changed() {
					layout[i].size = size
					saveLayout(p.App, layout)
				}
				ui.Row(c).Wrap().Gap(4).Children(func() {
					if nui.Btn(c, nui.T("Move up"), "", nui.BtnDefault, nui.BtnXs).Disabled(i == 0).Clicked() {
						layout[i-1], layout[i] = layout[i], layout[i-1]
						saveLayout(p.App, layout)
					}
					if nui.Btn(c, nui.T("Move down"), "", nui.BtnDefault, nui.BtnXs).Disabled(i+1 == len(layout)).Clicked() {
						layout[i+1], layout[i] = layout[i], layout[i+1]
						saveLayout(p.App, layout)
					}
					if nui.Btn(c, nui.T("Remove"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
						saveLayout(p.App, slices.Delete(slices.Clone(layout), i, i+1))
					}
				})
			})
		}
		for _, kind := range widgetKinds() {
			present := slices.ContainsFunc(layout, func(w widget) bool { return w.kind == kind })
			if !present && len(layout) < 8 && nui.Btn(c.Key(kind+"-add"), nui.T("Add {0}", widgetTitle(kind)), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				saveLayout(p.App, append(slices.Clone(layout), widget{kind, "medium"}))
			}
		}
	}, func() {
		if nui.Btn(c, nui.T("Reset to defaults"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			p.App.SaveSettings(func(s *nui.Settings) { s.HomeWidgets = "" })
		}
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Close"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			*open = false
		}
	})
}

func active(agent client.Agent) bool {
	return agent.Status == client.StatusRunning || agent.Status == client.StatusWaiting || agent.Status == "stuck"
}

func running(c *ui.Context, p *nui.Page, w *client.Workspace, limit int) {
	shown := 0
	for _, agent := range w.Agents {
		if !active(agent) {
			continue
		}
		ui.Row(c.Key(agent.ID)).Gap(6).Children(func() {
			nui.AgentDot(c, agent, 8)
			label := cmp.Or(agent.Name, agent.TaskDesc, agent.ID)
			if program := cmp.Or(agent.ProgramName, agent.Program); program != "" {
				label += " · " + program
			}
			if agent.Device != "" {
				label += " · " + agent.Device
			}
			link(c, label, "/session/"+agent.ID, p)
		})
		shown++
		if shown == limit {
			break
		}
	}
	if shown == 0 {
		muted(c, nui.T("No agents running"))
	}
	link(c, nui.T("Team board"), "/board", p)
}

func latest(w *client.Workspace) []client.Deliverable {
	var items []client.Deliverable
	for _, item := range w.Deliverables {
		if item.Presented && !item.Hidden {
			items = append(items, item)
		}
	}
	slices.SortStableFunc(items, func(a, b client.Deliverable) int { return b.Created.Compare(a.Created) })
	return items
}

func deliverables(c *ui.Context, p *nui.Page, w *client.Workspace, limit int) {
	items := latest(w)
	for _, item := range items[:min(limit, len(items))] {
		ui.Row(c.Key(item.ID)).Wrap().Gap(4).Children(func() {
			link(c, item.Title, "/deliverables/"+item.ID, p)
			if i := slices.IndexFunc(w.Events, func(e client.Event) bool { return e.ID == item.EventID }); i >= 0 {
				link(c, w.Events[i].Title, eventRoute(item.EventID), p)
			}
		})
	}
	if len(items) == 0 {
		muted(c, nui.T("No deliverables yet"))
	}
	link(c, nui.T("Deliverables"), "/deliverables", p)
}

func projects(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, limit int) {
	taskProjects := make(map[string]string, len(w.Tasks))
	for _, task := range w.Tasks {
		taskProjects[task.ID] = task.ProjectID
	}
	items := latest(w)
	for _, project := range w.Projects[:min(limit, len(w.Projects))] {
		ui.Column(c.Key(project.ID)).Gap(3).Padding(6, 0).Children(func() {
			ui.Row(c).Wrap().Gap(4).Children(func() {
				link(c, cmp.Or(project.Name, project.ID), "/board?project="+project.ID, p)
				if nui.Btn(c, nui.T("Memory"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					openMemory(p, st, project)
				}
			})
			var nearest client.Event
			for _, event := range w.Events {
				if event.ProjectID == project.ID && event.Status != "done" && !event.DeadlineAt.IsZero() &&
					(nearest.ID == "" || event.DeadlineAt.Before(nearest.DeadlineAt)) {
					nearest = event
				}
			}
			if nearest.ID != "" {
				link(c, nearest.Title+" · "+nui.RunTime(nearest.DeadlineAt, true), eventRoute(nearest.ID), p)
			}
			agents, attention := 0, 0
			for _, agent := range w.Agents {
				if taskProjects[agent.TaskID] == project.ID && active(agent) {
					agents++
				}
			}
			for _, item := range w.Attention {
				if cmp.Or(item.ProjectID, taskProjects[item.TaskID]) == project.ID {
					attention++
				}
			}
			muted(c, nui.T("{0} active · {1} need attention", agents, attention))
			for _, item := range items {
				if taskProjects[item.TaskID] == project.ID {
					link(c, item.Title, "/deliverables/"+item.ID, p)
					break
				}
			}
		})
	}
	if len(w.Projects) == 0 {
		muted(c, nui.T("No projects yet"))
	}
}

func quotaButton(c *ui.Context, p *nui.Page, w *client.Workspace) {
	window := func(kind string) string {
		var remaining float64
		count := 0
		now := time.Now()
		for _, account := range w.Accounts {
			if account.Error != "" {
				continue
			}
			for _, quota := range account.Windows {
				if quota.Kind != kind || quota.Scope != "" {
					continue
				}
				used := quota.UsedPercent
				if !quota.ResetAt.IsZero() && !quota.ResetAt.After(now) {
					used = 0
				}
				remaining += min(100.0, max(0.0, 100-used))
				count++
			}
		}
		if count == 0 {
			return "—"
		}
		return fmt.Sprintf("%.0f%%", remaining/float64(count))
	}
	link(c, nui.T("Quota · 5h {0} · Week {1}", window("5h"), window("week")), "/routing", p)
}

func statusBar(c *ui.Context, p *nui.Page, w *client.Workspace) {
	bots, online, login := 0, 0, 0
	for _, a := range w.Agents {
		if !a.Offline && (a.Status == client.StatusRunning || a.Status == client.StatusIdle) {
			bots++
		}
	}
	for _, d := range w.Devices {
		if d.Online {
			online++
		}
	}
	for _, a := range w.Accounts {
		err := strings.ToLower(a.Error)
		if strings.Contains(err, "sign-in") || strings.Contains(err, "login") || strings.Contains(err, "unauthorized") {
			login++
		}
	}
	nui.Card(c).Padding(4, 8).Children(func() {
		ui.Row(c).Wrap().Gap(4).Children(func() {
			if !p.Phone {
				quotaButton(c, p, w)
			}
			link(c, nui.T("Bots online · {0}", bots), "/board", p)
			if idleN := nui.IdleSleepableCount(w); idleN > 0 && p.App.CanReclaimMembers() && nui.Can(w, "full") {
				if nui.Btn(c, nui.T("Sleep {0} idle", idleN), "moon", nui.BtnGhost, nui.BtnSm).Clicked() {
					p.App.SleepAllIdle()
				}
			}
			link(c, nui.T("Machines · {0} online · {1} offline", online, len(w.Devices)-online), "/devices", p)
			if login > 0 {
				link(c, nui.T("{0} need sign-in", login), "/routing", p)
			}
		})
	})
}
