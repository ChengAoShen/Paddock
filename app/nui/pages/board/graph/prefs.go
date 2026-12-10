package graph

import (
	"slices"
	"strings"
	"sync"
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
	// TidyAt is bumped by Tidy: the graph drops its order snapshot.
	TidyAt int64
}

var (
	prefsMu  sync.Mutex
	prefsNow = Prefs{GroupBy: ByProject, Sort: SortAttention, Dir: "lr", Spacing: "compact", Base: "auto",
		Fold: map[string]bool{}, Pos: map[GroupBy]map[string]Offset{}}
	prefsVer int
)

// CurrentPrefs returns the preferences now (a copy whose maps must not be
// changed: change them through SetPrefs).
func CurrentPrefs() Prefs {
	prefsMu.Lock()
	defer prefsMu.Unlock()
	return prefsNow
}

// SetPrefs changes the preferences: fn gets copies of the maps to change.
func SetPrefs(fn func(p *Prefs)) {
	prefsMu.Lock()
	defer prefsMu.Unlock()
	p := prefsNow
	p.Fold = cloneMap(p.Fold)
	pos := make(map[GroupBy]map[string]Offset, len(p.Pos))
	for k, v := range p.Pos {
		pos[k] = cloneMap(v)
	}
	p.Pos = pos
	p.PinTop = append([]string(nil), p.PinTop...)
	fn(&p)
	prefsNow = p
	prefsVer++
}

func prefsVersion() int {
	prefsMu.Lock()
	defer prefsMu.Unlock()
	return prefsVer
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
func Tidy() {
	SetPrefs(func(p *Prefs) {
		p.Pos[p.GroupBy] = map[string]Offset{}
		p.TidyAt = time.Now().UnixNano()
	})
}

// QuickFold sets the folding default and forgets the folds of trees and
// sub-agents (regions keep theirs), as the Layout menu's Folding does.
func QuickFold(base FoldBase) {
	SetPrefs(func(p *Prefs) {
		p.Base = base
		for k := range p.Fold {
			if !strings.HasPrefix(k, "g:p:") && !strings.HasPrefix(k, "g:d:") {
				delete(p.Fold, k)
			}
		}
	})
}

func setFold(key string, open bool) { SetPrefs(func(p *Prefs) { p.Fold[key] = open }) }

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

var (
	searchMu  sync.Mutex
	searchQ   string
	searchI   int
	searchVer int
)

// SetSearch shows the i-th match of q on the graph (opening its region,
// tree and sub-agents, and moving there); the other cards dim. "" ends it.
func SetSearch(q string, i int) {
	searchMu.Lock()
	defer searchMu.Unlock()
	if q == searchQ && i == searchI {
		return
	}
	searchQ, searchI = q, i
	searchVer++
}

func searchNow() (string, int, int) {
	searchMu.Lock()
	defer searchMu.Unlock()
	return searchQ, searchI, searchVer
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
	for _, p := range w.Approvals {
		m[p.SessionID]++
	}
	return m
}

// statusNames are the status regions' titles.
var statusNames = [][2]string{{"waiting", "Waiting for approval"}, {"error", "Error"}, {"running", "Running"}, {"idle", "Idle"}, {"stopped", "Stopped"}, {"done", "Done"}}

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
	tasks, projects := w.Tasks, w.Projects
	if len(w.Drafts) > 0 {
		tasks = append(slices.Clone(w.Tasks), client.DraftTasks(w)...)
		projects = append(slices.Clone(w.Projects), client.DraftProjects(w)...)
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
