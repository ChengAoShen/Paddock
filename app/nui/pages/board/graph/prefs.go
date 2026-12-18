package graph

import (
	"slices"
	"strings"

	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// Prefs are the graph's preferences, shared by the board's views and kept
// while the app runs (canvas.tsx's Prefs; the web keeps them in
// localStorage, here they live in memory).
type Prefs struct {
	GroupBy GroupBy
	Sort    SortMode
	Dir     Dir
	Spacing Spacing
	Base    FoldBase
	// Fold: "g:<group key>", "a:<agent id>", "l:<tree key>" → open.
	Fold map[string]bool
	// Pos are the dragged offsets, by grouping, then agent id.
	Pos    map[GroupBy]map[string]Offset
	PinTop []string
	// ShowAsleep controls whether sleeping/stopped agents appear on the Graph
	// (default false: hidden unless explicitly toggled on or searched).
	ShowAsleep bool
	// TidyAt is bumped by Tidy: the graph drops its order snapshot.
	TidyAt int64
}

// CurrentPrefs returns the preferences now (a copy whose maps must not be
// changed: change them through SetPrefs).
func CurrentPrefs(a *nui.App) Prefs {

	return pageStateOf(a).prefsNow
}

// SetPrefs changes the preferences: fn gets copies of the maps to change.
func SetPrefs(a *nui.App, fn func(p *Prefs)) {

	p := pageStateOf(a).prefsNow
	p.Fold = cloneMap(p.Fold)
	pos := make(map[GroupBy]map[string]Offset, len(p.Pos))
	for k, v := range p.Pos {
		pos[k] = cloneMap(v)
	}
	p.Pos = pos
	p.PinTop = append([]string(nil), p.PinTop...)
	fn(&p)
	pageStateOf(a).prefsNow = p
	pageStateOf(a).prefsVer++
}

func prefsVersion(a *nui.App) int {

	return pageStateOf(a).prefsVer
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

func setFold(a *nui.App, key string, open bool) { SetPrefs(a, func(p *Prefs) { p.Fold[key] = open }) }

// The English words of the choices (canvas.tsx), for menus: translate
// them with nui.T.
var (
	GroupWords = map[GroupBy]string{ByProject: "By project", ByDevice: "By machine", ByVendor: "By vendor", ByStatus: "By status"}
	SortWords  = map[SortMode]string{SortAttention: "Needs attention first", SortRecent: "Recent activity", SortName: "Name", SortCost: "Cost", SortCreated: "Created"}
	FoldWords  = map[FoldBase]string{"open": "Expand all", "closed": "Collapse all", "auto": "Only active"}
	SortModes  = []SortMode{SortAttention, SortRecent, SortName, SortCost, SortCreated}
	GroupBys   = []GroupBy{ByProject, ByDevice, ByVendor, ByStatus}
)

// ── Search, shared by the board's search field and the graph ──

// SetSearch shows the i-th match of q on the graph (opening its region,
// tree and sub-agents, and moving there); the other cards dim. "" ends it.
func SetSearch(a *nui.App, q string, i int) {

	if q == pageStateOf(a).searchQ && i == pageStateOf(a).searchI {
		return
	}
	pageStateOf(a).searchQ, pageStateOf(a).searchI = q, i
	pageStateOf(a).searchVer++
}

func searchNow(a *nui.App) (string, int, int) {

	return pageStateOf(a).searchQ, pageStateOf(a).searchI, pageStateOf(a).searchVer
}

// SearchQuery reports the active Graph search string ("" when none).
func SearchQuery(a *nui.App) string { return pageStateOf(a).searchQ }

// FilterAsleep hides sleeping agents on the Graph when showAsleep is false,
// while preserving any sleeping agent that has pending Attention or an active
// (non-sleeping) descendant so no live child is ever orphaned. A team whose
// agents are all asleep is not hidden: it is kept whole and named in
// stopped (agent ids), which the Graph draws in one Stopped region, folded
// until opened (StoppedRegion). hidden counts the sleeping agents left out
// of teams that still work.
func FilterAsleep(all []client.Agent, attn []client.AttentionItem, showAsleep bool) (kept []client.Agent, stopped map[string]bool, hidden int) {
	if showAsleep || len(all) == 0 {
		return all, nil, 0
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
		if !nui.Sleeping(a) || attnIDs[a.ID] {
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
	// A team is its task; an agent in none is a team of its own.
	team := func(a client.Agent) string {
		if a.TaskID != "" {
			return "t:" + a.TaskID
		}
		return "a:" + a.ID
	}
	working := map[string]bool{}
	for _, a := range all {
		if keep[a.ID] {
			working[team(a)] = true
		}
	}
	kept = make([]client.Agent, 0, len(all))
	for _, a := range all {
		switch {
		case keep[a.ID]:
			kept = append(kept, a)
		case !working[team(a)]:
			if stopped == nil {
				stopped = map[string]bool{}
			}
			stopped[a.ID] = true
			kept = append(kept, a)
		default:
			hidden++
		}
	}
	return kept, stopped, hidden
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
		Fold: pr.Fold, Offsets: offsets, Keep: keep, Hub: w.Hub.Name, ViewW: vw, ViewH: vh, Names: names, Workflows: wfs,
	}
}
