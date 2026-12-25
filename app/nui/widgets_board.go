package nui

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// What the board's views share (pages/board, its graph, timeline and
// columns, the approvals) and other pages may use: the board's filters,
// short paths, the quota windows' names and an agent's state pill. The
// sort and the graph's layout are package board/graph's Prefs. (The
// controls are in widgets.go and widgets_fields.go, the words for times
// and numbers in format.go.)

// ── The board's filters, in the route query ───────────────────
//   /board?view=graph|timeline|columns&project=<id>[,<id>]&status=running,waiting,error,done&agent=<program>[,…]&device=<name>[,…]

// BoardFilters are the board's filters (canvas.tsx BoardFilters).
type BoardFilters struct {
	Project, Status, Agent, Device []string
}

// BoardFilterKeys are the query's names of the filters, in the bar's order.
var BoardFilterKeys = []string{"project", "status", "agent", "device"}

// BoardFiltersOf reads the filters from a page's query.
func BoardFiltersOf(p *Page) BoardFilters {
	return BoardFilters{
		Project: projectFilter(p.Query("project")), Status: projectFilter(p.Query("status")),
		Agent: projectFilter(p.Query("agent")), Device: projectFilter(p.Query("device")),
	}
}

// Get is one filter's values by its query name.
func (f *BoardFilters) Get(key string) *[]string {
	switch key {
	case "project":
		return &f.Project
	case "status":
		return &f.Status
	case "agent":
		return &f.Agent
	}
	return &f.Device
}

// Any tells whether any filter is set.
func (f BoardFilters) Any() bool {
	return len(f.Project)+len(f.Status)+len(f.Agent)+len(f.Device) > 0
}

// BoardQuery is the board's path with some query parameters changed
// (canvas.tsx setBoardQuery): "" or nil removes one; the task goes.
//
//	p.Go(nui.BoardQuery(p, map[string]string{"view": "timeline"}))
func BoardQuery(p *Page, patch map[string]string) string {
	keys := []string{"view", "project", "status", "agent", "device"}
	vals := map[string]string{}
	for _, k := range keys {
		vals[k] = p.Query(k)
	}
	for k, v := range patch {
		vals[k] = v
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	var q []string
	for _, k := range keys {
		if v := vals[k]; v != "" {
			q = append(q, k+"="+v)
		}
	}
	if len(q) == 0 {
		return "/board"
	}
	return "/board?" + strings.Join(q, "&")
}

// Keep is what the filters keep, nil when there are none (filterKeep).
func (f BoardFilters) Keep(w *client.Workspace) func(client.Agent) bool {
	if !f.Any() {
		return nil
	}
	proj := NewBoardProjects(w)
	return func(a client.Agent) bool {
		if len(f.Project) > 0 && !slices.Contains(f.Project, proj.Agent(a)) {
			return false
		}
		if len(f.Agent) > 0 && !slices.Contains(f.Agent, a.Program) {
			return false
		}
		if len(f.Device) > 0 && !slices.ContainsFunc(f.Device, func(d string) bool { return SameMachine(w, d, a.Device) }) {
			return false
		}
		if len(f.Status) > 0 {
			ok := false
			for _, st := range f.Status {
				switch st {
				case "running":
					ok = ok || client.Busy(a.State)
				case "waiting":
					ok = ok || a.Shown() == client.StatusWaiting
				default:
					// The word on its card, not the status under it: an
					// agent asleep is Idle or Done there.
					ok = ok || string(a.Shown()) == st
				}
			}
			if !ok {
				return false
			}
		}
		return true
	}
}

// NoProject is the project filter's value for what belongs to no listed
// project: shown as "Unsorted", so nothing at work drops off the board
// when a project is chosen.
const NoProject = "-"

// BoardProjects finds the project of the board's agents and tasks. An agent
// belongs to its task's project when that project is listed; else to the
// listed project whose folder holds its own (a worktree under
// .paddock/worktrees/ counts as its repository, the deepest folder wins);
// else to its parent's; else to none (NoProject). A task belongs to its
// project, else to its lead's, else to its first agent's.
type BoardProjects struct {
	listed map[string]bool
	paths  []client.Project // longest path first
	task   map[string]*client.Task
	agent  map[string]*client.Agent
	byTask map[string][]*client.Agent
	memo   map[string]string
}

// NewBoardProjects indexes a workspace's projects, tasks and agents.
func NewBoardProjects(w *client.Workspace) *BoardProjects {
	po := &BoardProjects{listed: map[string]bool{}, task: map[string]*client.Task{}, agent: map[string]*client.Agent{},
		byTask: map[string][]*client.Agent{}, memo: map[string]string{}}
	if w == nil {
		return po
	}
	for _, p := range w.Projects {
		po.listed[p.ID] = true
		if p.Path != "" {
			po.paths = append(po.paths, p)
		}
	}
	sort.SliceStable(po.paths, func(i, j int) bool { return len(po.paths[i].Path) > len(po.paths[j].Path) })
	for i := range w.Tasks {
		po.task[w.Tasks[i].ID] = &w.Tasks[i]
	}
	for i := range w.Agents {
		a := &w.Agents[i]
		po.agent[a.ID] = a
		po.byTask[a.TaskID] = append(po.byTask[a.TaskID], a)
	}
	return po
}

// Agent is the project of an agent: a listed project's id, or NoProject.
func (po *BoardProjects) Agent(a client.Agent) string {
	if id, ok := po.memo[a.ID]; ok && a.ID != "" {
		return id
	}
	id := po.agentOnce(a, 0)
	if a.ID != "" {
		po.memo[a.ID] = id
	}
	return id
}

func (po *BoardProjects) agentOnce(a client.Agent, depth int) string {
	if t := po.task[a.TaskID]; t != nil && po.listed[t.ProjectID] {
		return t.ProjectID
	}
	if id := po.Dir(a.Dir); id != NoProject {
		return id
	}
	if p := po.agent[a.ParentID]; p != nil && p.ID != a.ID && depth < 32 {
		if id, ok := po.memo[p.ID]; ok {
			return id
		}
		return po.agentOnce(*p, depth+1)
	}
	return NoProject
}

// Dir is the listed project whose folder holds dir, or NoProject.
func (po *BoardProjects) Dir(dir string) string {
	if dir == "" {
		return NoProject
	}
	root := client.CheckoutOf(dir)
	for _, p := range po.paths {
		if root == p.Path || strings.HasPrefix(root, strings.TrimSuffix(p.Path, "/")+"/") {
			return p.ID
		}
	}
	return NoProject
}

// Task is the project of a task: a listed project's id, or NoProject.
func (po *BoardProjects) Task(t client.Task) string {
	if po.listed[t.ProjectID] {
		return t.ProjectID
	}
	if a := po.agent[t.Lead]; a != nil {
		if id := po.Agent(*a); id != NoProject {
			return id
		}
	}
	for _, a := range po.byTask[t.ID] {
		if id := po.Agent(*a); id != NoProject {
			return id
		}
	}
	return NoProject
}

// ProjectName is a project's name for the board's lists: "Unsorted" for
// NoProject, the id itself for one not listed.
func ProjectName(w *client.Workspace, id string) string {
	if id == NoProject || id == "" {
		return T("Unsorted")
	}
	if w != nil {
		for _, p := range w.Projects {
			if p.ID == id {
				return p.Name
			}
		}
	}
	return id
}

// ApprovalsOf counts the approvals waiting for each session.
func ApprovalsOf(w *client.Workspace) map[string]int {
	m := map[string]int{}
	for _, p := range w.Approvals {
		m[p.SessionID]++
	}
	return m
}

// StatusOrder ranks statuses for sorting tasks (lib.ts statusOrder).
var StatusOrder = map[client.Status]int{
	client.StatusWaiting: 0, client.StatusError: 1, client.StatusRunning: 2, client.StatusStarting: 2,
	client.StatusQueued: 3, client.StatusIdle: 4, client.StatusDone: 5, client.StatusStopped: 6,
}

// SortTasks orders tasks by status, then the latest first (board.tsx).
func SortTasks(w *client.Workspace) []client.Task {
	out := append([]client.Task(nil), w.Tasks...)
	ord := func(s client.Status) int {
		if o, ok := StatusOrder[s]; ok {
			return o
		}
		return 9
	}
	sort.SliceStable(out, func(i, j int) bool {
		if d := ord(out[i].Status) - ord(out[j].Status); d != 0 {
			return d < 0
		}
		return out[i].Updated.After(out[j].Updated)
	})
	return out
}

// ── Text ────────────────────────────────────────────────────

var pathRe = regexp.MustCompile(`\b(?:https?://)?[\w@.~+-]+(?:/[\w@.~%+=-]*){2,}`)

// ShortPaths cuts the paths and links of a one-line status to what tells
// them apart (lib.ts shortPaths): internal/auth/passkey.go → passkey.go,
// https://stripe.com/docs/api → stripe.com/…/api. Give the full text in a
// tooltip.
func ShortPaths(s string) string {
	return pathRe.ReplaceAllStringFunc(s, func(m string) string {
		url := ""
		if strings.HasPrefix(m, "http://") || strings.HasPrefix(m, "https://") {
			url = m[strings.Index(m, "//")+2:]
		}
		src := m
		if url != "" {
			src = url
		}
		var parts []string
		for _, p := range strings.Split(src, "/") {
			if p != "" {
				parts = append(parts, p)
			}
		}
		if len(parts) == 0 {
			return m
		}
		if url != "" {
			if len(parts) > 2 {
				return parts[0] + "/…/" + parts[len(parts)-1]
			}
			return strings.Join(parts, "/")
		}
		return parts[len(parts)-1]
	})
}

// SubAgents says how many sub-agents: "1 sub-agent", "3 sub-agents".
func SubAgents(n int) string {
	if n == 1 {
		return T("1 sub-agent")
	}
	return T("{0} sub-agents", n)
}

// WindowNames are quota windows' names (lib.ts windowName), English.
var WindowNames = map[string]string{
	"5h": "5 hours", "weekly": "This week", "week": "This week", "daily": "Today", "day": "Today", "monthly": "This month", "month": "This month",
	"balance": "Balance", "requests": "Requests", "": "Usage",
}

// QuotaWindowName gives the localized label, including any model scope.
func QuotaWindowName(w client.QuotaWindow) string {
	name, ok := WindowNames[w.Kind]
	if !ok {
		name = w.Kind
	}
	name = T(name)
	if w.Scope != "" {
		name += " · " + T(w.Scope)
	}
	return name
}

// Tightest is an account's most used quota window (ui.tsx tightest).
func Tightest(ws []client.QuotaWindow) (client.QuotaWindow, bool) {
	best, ok := client.QuotaWindow{}, false
	now := time.Now()
	for _, w := range ws {
		w = w.Current(now)
		if w.Kind != "balance" && (!ok || w.UsedPercent > best.UsedPercent) {
			best, ok = w, true
		}
	}
	if !ok && len(ws) > 0 {
		return ws[0], true
	}
	return best, ok
}

var vendorColors = map[string]string{
	"claude": "#d97757", "claudecode": "#d97757", "anthropic": "#d97757", "openai": "#10a37f", "codex": "#10a37f", "chatgpt": "#10a37f",
	"gemini": "#4c7cf3", "geminicli": "#4c7cf3", "antigravity": "#4c7cf3", "google": "#4c7cf3", "githubcopilot": "#24292f", "copilot": "#24292f",
	"zhipu": "#3859ff", "zai": "#3859ff", "glm": "#3859ff", "minimax": "#e8336e", "hunyuan": "#0052d9", "kimi": "#111111", "moonshot": "#111111",
	"volcengine": "#3c6df0", "doubao": "#3c6df0", "deepseek": "#4d6bfe", "qwen": "#615ced", "bailian": "#615ced", "opencode": "#6e6e73",
	"xai": "#111111", "grok": "#111111", "mistral": "#fa520f", "openrouter": "#6467f2", "ollama": "#111111", "stepfun": "#005aff",
}

// VendorColor is a vendor's color for bars (ui.tsx vendorColor), or def.
func VendorColor(icon string, def style.Color) style.Color {
	if h, ok := vendorColors[strings.ToLower(icon)]; ok {
		return style.Hex(h)
	}
	return def
}

// Can tells whether this device may do what needs a permission on the Hub
// (lib.ts can): "view", "approve" or "full".
func Can(w *client.Workspace, need string) bool {
	rank := map[string]int{"view": 1, "approve": 2, "full": 3}
	p := "full"
	if w != nil && w.Hub.Perm != "" {
		p = w.Hub.Perm
	}
	return rank[p] >= rank[need]
}

// ── An agent's state ────────────────────────────────────────

// StatePill is an agent's state in the mockup's words (board.tsx
// StatePill): offline, waiting for approval, coordinating, or its status.
func StatePill(a client.Agent, w *client.Workspace) ui.Element {
	waiting := 0
	for _, p := range w.Approvals {
		if p.SessionID == a.ID {
			waiting++
		}
	}
	if a.Offline {
		return Pill(T("Offline"), ToneWarn)
	}
	if IsHistory(a) {
		return Pill(T("Handed off"), ToneGray) // history: not stopped work to resume
	}
	if waiting > 0 || a.Shown() == client.StatusWaiting {
		return Pill(T("Waiting for approval"), ToneWarn)
	}
	if a.Role == client.RoleLead && a.Status == client.StatusRunning {
		for _, x := range w.Agents {
			if x.TaskID == a.TaskID && x.Role != client.RoleLead && x.Role != client.RoleSubagent && x.Status == client.StatusRunning {
				return Pill(T("Coordinating"), ToneAccent)
			}
		}
	}
	if a.Asleep {
		return Pill(AsleepText(a), ToneGray)
	}
	if a.Background {
		return Pill(T("Running in the background"), ToneOK)
	}
	tone := ToneGray
	switch a.Status {
	case client.StatusRunning, client.StatusStarting:
		tone = ToneOK
	case client.StatusError:
		tone = ToneError
	}
	return Pill(StatusText(a.Status), tone)
}
