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
	nui.RegisterWidget(nui.WidgetDef{Kind: "bot", Title: func() string { return nui.T("Secretary Bot") },
		Route: func(w *client.Workspace) string { _, r := botRoute(w); return r },
		Idle:  botIdle,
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
	nui.RegisterWidget(nui.WidgetDef{Kind: "projects", Title: func() string { return nui.T("Project overview") },
		Route: func(*client.Workspace) string { return "/board" },
		Count: runningProjects,
		Body: func(c *ui.Context, p *nui.Page, w *client.Workspace, size nui.WidgetSize) {
			projects(c, p, w, homeState(p.App), size.Rows())
		}})
	nui.RegisterWidget(nui.WidgetDef{Kind: "devices", Title: func() string { return nui.T("Devices") },
		Route: func(*client.Workspace) string { return "/devices" },
		Body:  devices})
}

// botIdle: the Secretary Bot is off, or has said nothing and proposes
// nothing; its card is then as tall as its line and its input.
func botIdle(p *nui.Page, w *client.Workspace) bool {
	sec := w.Secretary
	return (sec == nil || !sec.Enabled || sec.Last == "") && homeState(p.App).proposal == nil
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

// defaultGrid is the layout before the person arranged one (PLAN-整修
// 2.3): the Secretary Bot taking the left column, the projects under it;
// what needs them, what
// runs and the agents' organization in the middle; quota and what is
// planned on the right, where requests go between them. On a phone
// one list. Whoever arranged the old Overview keeps their widgets in
// place of Running.
func defaultGrid(s nui.Settings) nui.GridLayout {
	md := func(kind string) nui.GridItem { return nui.GridItem{Kind: kind, Size: nui.WidgetMedium} }
	middle := []nui.GridItem{md("running")}
	if s.HomeWidgets != "" {
		middle = oldWidgets(s.HomeWidgets)
	}
	phone := append([]nui.GridItem{md("attention"), md("bot")}, middle...)
	// Under the Bot, the projects: the Bot fills the column while it
	// talks; off, it is one line and the projects take the room.
	left := []nui.GridItem{{Kind: "bot", Size: nui.WidgetFull}}
	if !slices.ContainsFunc(middle, func(it nui.GridItem) bool { return it.Kind == "projects" }) {
		left = append(left, md("projects"))
	}
	return nui.GridLayout{
		Desktop: [][]nui.GridItem{
			left,
			append(append([]nui.GridItem{md("attention")}, middle...), nui.GridItem{Kind: "orgchart", Size: nui.WidgetLarge}),
			{md("quota"), md("routing"), md("planned")},
		},
		Phone: append(phone, md("quota")),
	}
}

// presets are the layouts edit mode offers: the Secretary Bot first (the
// default as it is before anything was arranged), the team first, quota
// first.
func presets() []nui.GridPreset {
	it := func(kind string, size nui.WidgetSize) nui.GridItem { return nui.GridItem{Kind: kind, Size: size} }
	md := nui.WidgetMedium
	return []nui.GridPreset{
		{Title: func() string { return nui.T("Bot first") }, Layout: defaultGrid(nui.Settings{})},
		{Title: func() string { return nui.T("Team first") }, Layout: nui.GridLayout{
			Desktop: [][]nui.GridItem{
				{it("orgchart", nui.WidgetFull)},
				{it("timeline", nui.WidgetLarge), it("running", md)},
				{it("attention", md), it("projects", md)},
			},
			Phone: []nui.GridItem{it("attention", md), it("orgchart", md), it("timeline", md), it("running", md)},
		}},
		{Title: func() string { return nui.T("Quota first") }, Layout: nui.GridLayout{
			Desktop: [][]nui.GridItem{
				{it("quota", nui.WidgetLarge), it("routing", md)},
				{it("planned", nui.WidgetLarge)},
				{it("attention", md), it("running", md)},
			},
			Phone: []nui.GridItem{it("attention", md), it("quota", nui.WidgetLarge), it("planned", md)},
		}},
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
	// What the Overview's status line offered: idle members put to sleep.
	if idleN := nui.IdleSleepableCount(w); idleN > 0 && p.App.CanReclaimMembers() && nui.Can(w, "full") {
		ui.Row(c).Children(func() {
			if nui.Btn(c, nui.T("Sleep {0} idle", idleN), "moon", nui.BtnGhost, nui.BtnSm).MarginLeft(-10).Clicked() {
				p.App.SleepAllIdle()
			}
		})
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

// runningProjects is how many projects have an agent at work.
func runningProjects(w *client.Workspace) int {
	taskProjects := tasksByProject(w)
	n := 0
	for _, project := range w.Projects {
		if _, _, running := projectState(w, project.ID, taskProjects); running {
			n++
		}
	}
	return n
}

func tasksByProject(w *client.Workspace) map[string]string {
	out := make(map[string]string, len(w.Tasks))
	for _, task := range w.Tasks {
		out[task.ID] = task.ProjectID
	}
	return out
}

// projects is the Project overview: how many run, then a line per
// project: its state, its nearest deadline, its latest deliverable.
func projects(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, limit int) {
	if len(w.Projects) == 0 {
		nui.WidgetEmpty(c, nui.T("No projects yet"))
		return
	}
	taskProjects := tasksByProject(w)
	nui.Note(c, nui.T("{0} of {1} projects running", runningProjects(w), len(w.Projects)))
	items := latest(w)
	k := nui.Tok(c)
	for _, project := range w.Projects[:min(limit, len(w.Projects))] {
		ui.Box(c.Key("rule:" + project.ID)).Height(1).Background(k.Hairline).Shrink(0)
		ui.Column(c.Key(project.ID)).Gap(2).PaddingTop(4).MinWidth(0).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
				label, tone, _ := projectState(w, project.ID, taskProjects)
				link(c, cmp.Or(project.Name, project.ID), "/board?project="+project.ID, p)
				ui.Spacer(c)
				nui.Pill(c, label, tone).Shrink(0)
				if nui.Btn(c, nui.T("Memory"), "", nui.BtnGhost, nui.BtnSm).Shrink(0).Clicked() {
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
				link(c, nui.T("Due {0}", nui.RunTime(nearest.DeadlineAt, true))+" · "+nearest.Title, eventRoute(nearest.ID), p)
			}
			for _, item := range items {
				if taskProjects[item.TaskID] == project.ID {
					link(c, nui.T("Delivered: {0}", item.Title), "/deliverables/"+item.ID, p)
					break
				}
			}
		})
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
	if login := needSignIn(w); login > 0 {
		link(c, nui.T("{0} need sign-in", login), "/routing", p)
	}
}

// needSignIn is how many accounts must be signed in to again.
func needSignIn(w *client.Workspace) int {
	n := 0
	for _, a := range w.Accounts {
		err := strings.ToLower(a.Error)
		if strings.Contains(err, "sign-in") || strings.Contains(err, "login") || strings.Contains(err, "unauthorized") {
			n++
		}
	}
	return n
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
