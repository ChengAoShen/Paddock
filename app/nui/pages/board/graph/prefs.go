package graph

import (
	"cmp"
	"slices"
	"strings"

	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// Prefs are the graph's preferences, shared by the board's views and kept
// between launches through the App's SavePref (canvas.tsx's Prefs).
type Prefs struct {
	GroupBy GroupBy  `json:"group_by,omitempty"`
	Sort    SortMode `json:"sort,omitempty"`
	Dir     Dir      `json:"dir,omitempty"`
	Spacing Spacing  `json:"spacing,omitempty"`
	Base    FoldBase `json:"base,omitempty"`
	// Fold: "g:<group key>", "a:<agent id>", "l:<tree key>" → open.
	Fold map[string]bool `json:"fold,omitempty"`
	// Pos are the dragged offsets, by grouping, then agent id.
	Pos    map[GroupBy]map[string]Offset `json:"pos,omitempty"`
	PinTop []string                      `json:"pin_top,omitempty"`
	// Manual is the person's own order, by grouping (SortManual; kept while
	// another sort is chosen).
	Manual map[GroupBy]*Arranged `json:"manual,omitempty"`
	// ShowAsleep controls whether sleeping/stopped agents appear on the Graph
	// (default false: hidden unless explicitly toggled on or searched); not
	// kept.
	ShowAsleep bool `json:"-"`
	// TidyAt is bumped by Tidy: the graph drops its order snapshot.
	TidyAt int64 `json:"-"`
}

// loadPrefs are the preferences kept, over the defaults.
func loadPrefs(a *nui.App) Prefs {
	p := Prefs{GroupBy: ByProject, Sort: SortAttention, Dir: "lr", Spacing: "compact", Base: "auto"}
	a.LoadPref("graph", &p)
	p.Fold = cloneMap(p.Fold)
	p.Pos = cloneMap(p.Pos)
	p.Manual = cloneMap(p.Manual)
	return p
}

// CurrentPrefs returns the preferences now, followed in a binding (their
// maps must not be changed: change them through SetPrefs).
func CurrentPrefs(a *nui.App) Prefs { return pageStateOf(a).prefs.Get().Prefs }

// SetPrefs changes the preferences: fn gets copies of the maps to change.
func SetPrefs(a *nui.App, fn func(p *Prefs)) {
	v := pageStateOf(a).prefs.Peek()
	p := v.Prefs
	p.Fold = cloneMap(p.Fold)
	pos := make(map[GroupBy]map[string]Offset, len(p.Pos))
	for k, v := range p.Pos {
		pos[k] = cloneMap(v)
	}
	p.Pos = pos
	p.PinTop = append([]string(nil), p.PinTop...)
	p.Manual = cloneMap(p.Manual) // an order in it is never changed, but replaced
	fn(&p)
	pageStateOf(a).prefs.Set(prefsVal{p, v.ver + 1})
	a.SavePref("graph", p)
}

func cloneMap[K comparable, V any](m map[K]V) map[K]V {
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Tidy lays the graph out again: forgets dragged positions (of the
// grouping shown) and the order snapshot.
func Tidy(a *nui.App) {
	SetPrefs(a, func(p *Prefs) {
		p.Pos[p.GroupBy] = map[string]Offset{}
		p.TidyAt = time.Now().UnixNano()
	})
}

// QuickFold sets the folding default and forgets the folds of trees and
// sub-agents (regions keep theirs), as the Layout menu's Folding does.
func QuickFold(a *nui.App, base FoldBase) {
	SetPrefs(a, func(p *Prefs) {
		p.Base = base
		for k := range p.Fold {
			if !strings.HasPrefix(k, "g:p:") && !strings.HasPrefix(k, "g:d:") {
				delete(p.Fold, k)
			}
		}
	})
}

// SetSort chooses the order. The person's own is the one they made; with
// none made yet, it is the order shown.
func SetSort(a *nui.App, mode SortMode) {
	g, pr := pageStateOf(a).last, pageStateOf(a).prefs.Peek()
	var shown *Arranged
	if mode == SortManual && pr.Manual[pr.GroupBy] == nil && g != nil && g.s.place != nil {
		shown = g.s.place.arranged(nil)
		g.keepPlace(g.s.place)
	}
	SetPrefs(a, func(p *Prefs) {
		p.Sort = mode
		if shown != nil {
			p.Manual[p.GroupBy] = shown
		}
	})
}

// SortBoard orders a flat list as the board's sort says (SortAgents), or as
// the person put the projects and tasks.
func SortBoard(a *nui.App, w *client.Workspace, list []client.Agent) []client.Agent {
	pr := CurrentPrefs(a)
	out := SortAgents(list, pr.Sort, nui.ApprovalsOf(w))
	if pr.Sort != SortManual || w == nil {
		return out
	}
	ranks, tasks := pr.Manual[ByProject].ranks(), map[string][2]int{}
	rank := func(key string) int {
		if r, ok := ranks[key]; ok {
			return r
		}
		return len(ranks)
	}
	all, _ := boardTasks(w)
	for _, t := range all {
		tasks[t.ID] = [2]int{rank("p:" + t.ProjectID), rank("t:" + t.ID)}
	}
	slices.SortStableFunc(out, func(a, b client.Agent) int {
		x, y := tasks[a.TaskID], tasks[b.TaskID]
		return cmp.Or(x[0]-y[0], x[1]-y[1])
	})
	return out
}

func setFold(a *nui.App, key string, open bool) { SetPrefs(a, func(p *Prefs) { p.Fold[key] = open }) }

// The English words of the choices (canvas.tsx), for menus: translate
// them with nui.T.
var (
	GroupWords = map[GroupBy]string{ByProject: "By project", ByDevice: "By machine", ByVendor: "By vendor", ByStatus: "By status"}
	SortWords  = map[SortMode]string{SortAttention: "Needs attention first", SortRecent: "Recent activity", SortName: "Name", SortCost: "Cost", SortCreated: "Created", SortManual: "Manual"}
	FoldWords  = map[FoldBase]string{"open": "Expand all", "closed": "Collapse all", "auto": "Only active"}
	SortModes  = []SortMode{SortAttention, SortRecent, SortName, SortCost, SortCreated, SortManual}
	GroupBys   = []GroupBy{ByProject, ByDevice, ByVendor, ByStatus}
)

// ── Search, shared by the board's search field and the graph ──

// SetSearch shows the i-th match of q on the graph (opening its region,
// tree and sub-agents, and moving there); the other cards dim. "" ends it.
func SetSearch(a *nui.App, q string, i int) {
	s := pageStateOf(a).search
	if v := s.Peek(); v.q != q || v.i != i {
		s.Set(searchVal{q, i, v.ver + 1})
	}
}

// SearchQuery is the active search ("" when none), followed.
func SearchQuery(a *nui.App) string { return pageStateOf(a).search.Get().q }

// FilterAsleep leaves idle members off the Graph unless showAsleep (the
// Layout menu's "Show idle members", off by default). Idle is quiet: no
// turn going, nothing waiting for the person, no error, no background
// task. A team's lead (an agent under no other) always stays, so every
// project and team keeps its place even when nobody in it works (its
// region reads idle, regionHead); an idle member with a working one under
// it stays too. hidden counts who was left out.
func FilterAsleep(all []client.Agent, attn []client.AttentionItem, showAsleep bool) (kept []client.Agent, hidden int) {
	if showAsleep || len(all) == 0 {
		return all, 0
	}
	byID := make(map[string]client.Agent, len(all))
	for _, a := range all {
		byID[a.ID] = a
	}
	attnIDs := make(map[string]bool, len(attn))
	for _, it := range attn {
		if it.SessionID != "" {
			attnIDs[it.SessionID] = true
		}
	}
	keep := make(map[string]bool, len(all))
	for _, a := range all {
		_, under := byID[a.ParentID]
		if !under || !IdleMember(a) || attnIDs[a.ID] {
			keep[a.ID] = true
			for pid, guard := a.ParentID, len(all); pid != "" && guard > 0; guard-- {
				if keep[pid] {
					break
				}
				keep[pid] = true
				parent, ok := byID[pid]
				if !ok {
					break
				}
				pid = parent.ParentID
			}
		}
	}
	kept = make([]client.Agent, 0, len(all))
	for _, a := range all {
		if keep[a.ID] {
			kept = append(kept, a)
		} else {
			hidden++
		}
	}
	return kept, hidden
}

// IdleMember: an agent that does nothing now and wants nothing of the
// person (idle, done, asleep or stopped, no items waiting, no background
// task). Drafts, planned members, background tasks and finished
// sub-agents (their "+n done" chip) are never idle members.
func IdleMember(a client.Agent) bool {
	if a.Draft || a.Planned || a.BgTask != "" || a.Ended || a.HandedTo != "" {
		return false
	}
	if a.Waiting > 0 || a.Background || client.Busy(a.State) {
		return false
	}
	switch a.Shown() {
	case client.StatusRunning, client.StatusStarting, client.StatusWaiting, client.StatusError, client.StatusQueued:
		return false
	}
	return true
}

type hitRef struct{ id, group string }

func hits(w *client.Workspace, q string) []hitRef {
	qs := strings.ToLower(strings.TrimSpace(q))
	if qs == "" || w == nil {
		return nil
	}
	var out []hitRef
	seen := map[string]bool{}
	add := func(id, group string) {
		if !seen[id] {
			seen[id] = true
			out = append(out, hitRef{id, group})
		}
	}
	has := func(ss ...string) bool {
		for _, s := range ss {
			if s != "" && strings.Contains(strings.ToLower(s), qs) {
				return true
			}
		}
		return false
	}
	agents := map[string]bool{}
	for _, a := range w.Agents {
		agents[a.ID] = true
		if IsHistory(a) {
			continue // no card of its own (history.go)
		}
		if has(a.Name, a.ProgramName, a.Model, a.Activity, a.Device, a.Branch) {
			add(a.ID, "")
		}
	}
	for _, t := range w.Tasks {
		if has(t.Title) {
			add("t:"+t.ID, "t:"+t.ID)
		}
	}
	for _, p := range w.Projects {
		if has(p.Name) {
			add("p:"+p.ID, "p:"+p.ID)
		}
	}
	for _, m := range w.Messages {
		if has(m.Text) && agents[m.From] {
			add(m.From, "")
		}
	}
	return out
}

// ApprovalsOf counts the pending approvals of each session.
func ApprovalsOf(w *client.Workspace) map[string]int {
	m := map[string]int{}
	for _, item := range w.Attention {
		if item.Kind == client.AttentionApproval {
			m[item.SessionID]++
		}
	}
	return m
}

// statusNames are the status regions' titles.
var statusNames = [][2]string{{"waiting", "Waiting for approval"}, {"error", "Error"}, {"running", "Running"}, {"idle", "Idle"}, {"stopped", "Stopped"}, {"done", "Done"}}

// boardTasks are the workspace's tasks, each in its project as the
// board's filters find it (nui.BoardProjects): a task whose project is not
// listed goes to its lead's folder's project, else to Unsorted, a region
// of its own (it was a region named by the project's raw id, or none).
func boardTasks(w *client.Workspace) ([]client.Task, []client.Project) {
	po := nui.NewBoardProjects(w)
	tasks := slices.Clone(w.Tasks)
	projects := slices.Clone(w.Projects)
	unsorted := false
	for i := range tasks {
		tasks[i].ProjectID = po.Task(tasks[i])
		unsorted = unsorted || tasks[i].ProjectID == nui.NoProject
	}
	if unsorted {
		projects = append(projects, client.Project{ID: nui.NoProject, Name: nui.T("Unsorted")})
	}
	return tasks, projects
}

// ownOrder is the person's order, while it is the sort.
func ownOrder(pr Prefs) *Arranged {
	if pr.Sort != SortManual {
		return nil
	}
	return pr.Manual[pr.GroupBy]
}

// InputFrom makes the layout's input from a workspace and the preferences.
// keep is what the filters keep (nil: no filter).
func InputFrom(w *client.Workspace, pr Prefs, keep map[string]bool, order map[string]int, offsets map[string]Offset, vw, vh float32) *Input {
	names := map[string]string{}
	for _, a := range w.Agents {
		names["v:"+a.Program] = a.ProgramName
	}
	for _, s := range statusNames {
		names["s:"+s[0]] = nui.T(s[1])
	}
	// a tree's title is its team's name as the sidebar says it: its task,
	// or, for a task the Hub named after its repository, its lead and
	// when it started (a rename of the lead wins)
	for _, a := range w.Agents {
		if a.TaskID != "" && (a.Role == client.RoleLead || a.ParentID == "") && a.Role != client.RoleSubagent && !nui.IsHistory(a) {
			if _, ok := names["t:"+a.TaskID]; !ok || a.Role == client.RoleLead {
				names["t:"+a.TaskID] = nui.TeamName(w, a)
			}
		}
	}
	var wfs []WorkflowRef
	for _, f := range w.Workflows {
		wfs = append(wfs, WorkflowRef{ID: f.ID, ProjectID: f.ProjectID, TaskID: f.TaskID, Title: f.Title})
	}
	// Hand-off history folds into the place it held (history.go).
	all := append(slices.Clone(w.Agents), client.PlannedAgents(w)...)
	all = append(all, client.DraftAgents(w)...) // drafts (client/drafts.go): their trees are tasks of their own
	// background tasks and ended sub-agents, small under their agent
	// (client/graphkids.go); the ended ones fold into its chip
	all = append(all, w.EndedSubs...)
	all = append(all, client.BackgroundAgents(w, time.Now())...)
	agents, _ := Folded(all)
	tasks, projects := boardTasks(w)
	if len(w.Drafts) > 0 {
		tasks = append(tasks, client.DraftTasks(w)...)
		projects = append(projects, client.DraftProjects(w)...)
		for _, t := range client.DraftTasks(w) {
			names["t:"+t.ID] = nonEmptyStr(t.Title, nui.T("New team"))
		}
	}
	return &Input{
		Agents: agents, Tasks: tasks, Projects: projects, Messages: w.Messages, Approvals: ApprovalsOf(w),
		GroupBy: pr.GroupBy, Sort: pr.Sort, Order: order, PinTop: pr.PinTop, Dir: pr.Dir, Spacing: pr.Spacing, Base: pr.Base,
		Fold: pr.Fold, Own: ownOrder(pr), Offsets: offsets, Keep: keep, Hub: w.Hub.Name, ViewW: vw, ViewH: vh, Names: names, Workflows: wfs,
	}
}
