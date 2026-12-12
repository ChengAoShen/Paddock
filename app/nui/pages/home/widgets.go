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

func init() {
	nui.RegisterWidget(nui.WidgetDef{Kind: "bot", Title: func() string { return nui.T("General Bot") },
		Route: func(w *client.Workspace) string { _, r := botRoute(w); return r },
		Body: func(c *ui.Context, p *nui.Page, w *client.Workspace, _ nui.WidgetSize) {
			composer(c, p, w, homeState(p.App))
		}})
	nui.RegisterWidget(nui.WidgetDef{Kind: "attention", Title: func() string { return nui.T("Needs you") },
		Route: func(*client.Workspace) string { return "/board?attention=1" },
		Count: func(w *client.Workspace) int { return len(w.Attention) },
		Body:  attention})
	nui.RegisterWidget(nui.WidgetDef{Kind: "running", Title: func() string { return nui.T("Running") },
		Route: func(*client.Workspace) string { return "/board" },
		Count: func(w *client.Workspace) int { return len(activeAgents(w)) },
		Body:  running})
	nui.RegisterWidget(nui.WidgetDef{Kind: "quota", Title: func() string { return nui.T("Quota") },
		Route: func(*client.Workspace) string { return "/quotas" },
		Body:  quotas})
	nui.RegisterWidget(nui.WidgetDef{Kind: "planned", Title: func() string { return nui.T("Planned tasks") },
		Route: func(*client.Workspace) string { return "/schedule" },
		Count: func(w *client.Workspace) int { return len(plans(w, time.Now())) },
		Body:  planned})
	nui.RegisterWidget(nui.WidgetDef{Kind: "deliverables", Title: func() string { return nui.T("New deliverables") },
		Route: func(*client.Workspace) string { return "/deliverables" },
		Body:  deliverables})
	nui.RegisterWidget(nui.WidgetDef{Kind: "projects", Title: func() string { return nui.T("Projects") },
		Route: func(*client.Workspace) string { return "/board" },
		Count: func(w *client.Workspace) int { return len(w.Projects) },
		Body: func(c *ui.Context, p *nui.Page, w *client.Workspace, size nui.WidgetSize) {
			projects(c, p, w, homeState(p.App), size.Rows())
		}})
	nui.RegisterWidget(nui.WidgetDef{Kind: "devices", Title: func() string { return nui.T("Devices") },
		Route: func(*client.Workspace) string { return "/devices" },
		Body:  devices})
}

// oldWidgets reads the list the Overview kept before the grid
// (Settings.HomeWidgets: "running:medium,projects:small"; "none" for none).
func oldWidgets(v string) []nui.GridItem {
	out := []nui.GridItem{}
	seen := map[string]bool{}
	for _, part := range strings.Split(v, ",") {
		kind, size, _ := strings.Cut(part, ":")
		if seen[kind] || !slices.Contains([]string{"running", "deliverables", "projects"}, kind) {
			continue
		}
		seen[kind] = true
		if size != "small" && size != "large" {
			size = "medium"
		}
		out = append(out, nui.GridItem{Kind: kind, Size: nui.WidgetSize(size)})
	}
	return out
}

// defaultGrid is the layout before the person arranged one: the General
// Bot taking the left column, what needs them and what runs in the
// middle, quota and what is planned on the right; on a phone one list.
// Whoever arranged the old Overview keeps their widgets, under Needs you.
func defaultGrid(s nui.Settings) nui.GridLayout {
	md := func(kind string) nui.GridItem { return nui.GridItem{Kind: kind, Size: nui.WidgetMedium} }
	middle := []nui.GridItem{md("running")}
	if s.HomeWidgets != "" {
		middle = oldWidgets(s.HomeWidgets)
	}
	phone := append([]nui.GridItem{md("attention"), md("bot")}, middle...)
	return nui.GridLayout{
		Desktop: [][]nui.GridItem{
			{{Kind: "bot", Size: nui.WidgetFull}},
			append([]nui.GridItem{md("attention")}, middle...),
			{md("quota"), md("routing"), md("planned")},
		},
		Phone: append(phone, md("quota")),
	}
}

func active(agent client.Agent) bool {
	return agent.Status == client.StatusRunning || agent.Status == client.StatusWaiting || agent.Status == "stuck"
}

func activeAgents(w *client.Workspace) []client.Agent {
	var out []client.Agent
	for _, agent := range w.Agents {
		if active(agent) {
			out = append(out, agent)
		}
	}
	return out
}

func running(c *ui.Context, p *nui.Page, w *client.Workspace, size nui.WidgetSize) {
	limit := size.Rows()
	shown := 0
	for _, agent := range activeAgents(w) {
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
		nui.WidgetEmpty(c, nui.T("No agents running"))
	}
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

func deliverables(c *ui.Context, p *nui.Page, w *client.Workspace, size nui.WidgetSize) {
	limit := size.Rows()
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
		nui.WidgetEmpty(c, nui.T("No deliverables yet"))
	}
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
			nui.Note(c, nui.T("{0} active · {1} need attention", agents, attention))
			for _, item := range items {
				if taskProjects[item.TaskID] == project.ID {
					link(c, item.Title, "/deliverables/"+item.ID, p)
					break
				}
			}
		})
	}
	if len(w.Projects) == 0 {
		nui.WidgetEmpty(c, nui.T("No projects yet"))
	}
}

// quotas are the pool's accounts, each its 5-hour and weekly windows
// (on one line when the widget is small).
func quotas(c *ui.Context, p *nui.Page, w *client.Workspace, size nui.WidgetSize) {
	shown := 0
	for _, a := range w.Accounts {
		if shown == size.Rows() {
			break
		}
		windows := slices.DeleteFunc(slices.Clone(a.Windows), func(q client.QuotaWindow) bool {
			return q.Scope != "" || (q.Kind != "5h" && q.Kind != "week" && q.Kind != "weekly")
		})
		if len(windows) == 0 {
			continue
		}
		shown++
		a.Windows = windows
		ui.Column(c.Key(a.ID)).Gap(4).MinWidth(0).Children(func() {
			ui.Text(c, cmp.Or(a.Label, a.Provider, nui.T("Account"))).FontSize(nui.FSSm).FontWeight(600).TextColor(nui.Tok(c).Text).SingleLine()
			nui.QuotaBars(c, a, size == nui.WidgetSmall)
		})
	}
	if shown == 0 {
		nui.WidgetEmpty(c, nui.T("No accounts with a quota yet."))
	}
}

// devices says how many machines are online, and names the offline ones.
func devices(c *ui.Context, p *nui.Page, w *client.Workspace, size nui.WidgetSize) {
	if len(w.Devices) == 0 {
		nui.WidgetEmpty(c, nui.T("No devices yet."))
		return
	}
	var offline []client.Device
	for _, d := range w.Devices {
		if !nui.DeviceOnline(w, d) {
			offline = append(offline, d)
		}
	}
	if len(offline) == 0 {
		nui.WidgetEmpty(c, nui.T("All {0} online", len(w.Devices)))
		return
	}
	nui.WidgetEmpty(c, nui.T("{0} online · {1} offline", len(w.Devices)-len(offline), len(offline)))
	for _, d := range offline[:min(size.Rows(), len(offline))] {
		ui.Row(c.Key(d.ID)).Gap(6).Children(func() {
			nui.Dot(c, nui.ToneDot(c, nui.DeviceTone(d)), 7)
			link(c, nui.MachineName(cmp.Or(d.Name, d.ID)), "/devices", p)
		})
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
