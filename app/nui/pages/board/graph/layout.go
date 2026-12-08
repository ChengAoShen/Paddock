package graph

// The graph's layout and sort, a faithful port of
// frontend/src/pages/canvas_layout.ts: pure functions, no UI, so they run
// anywhere (a goroutine, a test, a benchmark).
//
// Regions (a project, a machine, a vendor or a status) hold trees — one per
// task: lead → workers → sub-agents — laid out as layered tidy trees with
// nodes of different sizes, left to right (or top down). Trees sit in rows
// inside their region; regions are packed on a skyline so no large gaps
// stay. Order follows the sort mode but only changes when the caller
// applies a new order snapshot (Input.Order), so the graph doesn't jump.
// Manual drags are offsets from the automatic position that carry a node's
// subtree along; the tree's block grows to hold them, so other trees keep
// clear.

import (
	"math"
	"sort"
	"strings"
	"time"

	"paddock/app/client"
)

// NodeKind is what a card stands for.
type NodeKind string

const (
	KindLead    NodeKind = "lead"
	KindWorker  NodeKind = "worker"
	KindSub     NodeKind = "sub"
	KindChip    NodeKind = "chip"    // "+N sub-agents" or "+N earlier rounds"
	KindSummary NodeKind = "summary" // a folded tree
	KindStrip   NodeKind = "strip"   // a folded region
	KindWf      NodeKind = "wf"      // a workflow with no run now
	// KindAdvisor is a team's advisor: beside its lead, at the lead's
	// level, joined by a quiet "advise" edge; never one of the workers.
	KindAdvisor NodeKind = "advisor"
)

// IsAdvisor says whether an agent is a team's advisor (it reads and
// advises; it takes no tasks and counts as no worker).
func IsAdvisor(a *client.Agent) bool { return a != nil && a.Role == client.RoleAdvisor }

// working leaves a team's advisor out of a list of its agents (for the
// status, the attention rank and the counts): the list itself when only
// advisors are in it.
func working(list []*client.Agent) []*client.Agent {
	n := 0
	for _, a := range list {
		if !IsAdvisor(a) {
			n++
		}
	}
	if n == len(list) || n == 0 {
		return list
	}
	out := make([]*client.Agent, 0, n)
	for _, a := range list {
		if !IsAdvisor(a) {
			out = append(out, a)
		}
	}
	return out
}

// GroupBy names what makes the regions.
type GroupBy string

const (
	ByProject GroupBy = "project"
	ByDevice  GroupBy = "device"
	ByVendor  GroupBy = "vendor"
	ByStatus  GroupBy = "status"
)

// SortMode orders regions, trees and siblings.
type SortMode string

const (
	SortAttention SortMode = "attention"
	SortRecent    SortMode = "recent"
	SortName      SortMode = "name"
	SortCost      SortMode = "cost"
	SortCreated   SortMode = "created"
)

// Dir is the trees' direction: "lr" (left to right) or "tb" (top down).
type Dir string

// Spacing is "compact" or "spacious".
type Spacing string

// FoldBase is the folding default: "auto" (only active), "open", "closed".
type FoldBase string

// Node is a card on the graph, in world coordinates.
type Node struct {
	ID         string // the agent id; "chip:<parent>", "sum:<group key>" or "wf:<workflow id>"
	Kind       NodeKind
	X, Y, W, H float32
	Group      string // the region's key
	Sum        string // summary, strip: the key of the group it stands for
	Agent      *client.Agent
	Parent     string
	Hidden     int    // chip: how many sub-agents (or rounds) it stands for
	Rounds     string // chip: stands for a loop's earlier rounds; the tree's fold key
	Wf         string // wf: the workflow
	Ghost      bool   // an ancestor kept for context by a filter
	Pinned     bool   // dragged by hand
	IsNew      bool   // not in the previous layout: animates in
}

// Edge is a tree edge, parent to child, drawn as a soft curve. H: left to
// right. Flow: the latest team message runs along it (1 parent→child, -1
// back).
type Edge struct {
	ID             string
	Kind           string // dispatch | sub
	From, To       string
	H              bool
	X1, Y1, X2, Y2 float32
	Flow           int
	Time           time.Time
	Text           string
	Net            bool // the ends run on different machines
	Cross          bool // from a team's segment in one region to its parent in another
}

// Line is the latest team message between two agents not parent and child.
type Line struct {
	ID             string
	X1, Y1, X2, Y2 float32
	From, To, Text string
	Time           time.Time
	Side           string // up | right | none
	Net            bool
}

// Label is "Dispatched N subtasks" beside a lead.
type Label struct {
	ID   string
	X, Y float32
	N    int
}

// Group is a region or a tree in it (a task's team).
type Group struct {
	Key        string
	Level      string // region | tree
	Title      string
	Status     string
	Collapsed  bool
	X, Y, W, H float32
	Agents     []*client.Agent
	Approvals  int
	Cost       float64
	TaskID     string
	Trees      int
	Pinned     bool
	Big        bool
}

// Rect is a rectangle in world coordinates.
type Rect struct{ X, Y, W, H float32 }

// Layout is the laid-out graph.
type Layout struct {
	Nodes      []*Node
	Edges      []*Edge
	Lines      []*Line
	Labels     []*Label
	Groups     []*Group
	Bounds     Rect
	ByID       map[string]*Node
	GroupByKey map[string]*Group
	// Desired is the order the sort mode wants (region and tree keys,
	// agent ids), for the caller to apply as the next snapshot when it's
	// a good moment.
	Desired []string
}

// Offset is a manual drag of a node.
type Offset struct{ X, Y float32 }

// WorkflowRef is a workflow for the layout.
type WorkflowRef struct {
	ID, ProjectID, TaskID, Title string
}

// Input is what the layout reads.
type Input struct {
	Agents    []client.Agent
	Tasks     []client.Task
	Projects  []client.Project
	Messages  []client.TeamMessage
	Approvals map[string]int // session id → pending approvals
	GroupBy   GroupBy
	Sort      SortMode
	Order     map[string]int // the applied order snapshot; nil for none
	PinTop    []string       // region and tree keys pinned first
	Dir       Dir
	Spacing   Spacing
	Base      FoldBase
	Fold      map[string]bool   // "g:<group key>", "a:<agent id>", "l:<tree key>" → open
	Offsets   map[string]Offset // agent id → manual offset
	Keep      map[string]bool   // ids the filters keep (nil: no filter); ancestors stay as ghosts
	Hub       string            // this machine's name
	ViewW     float32           // the viewport, for "bigger than a screen" (0: unknown)
	ViewH     float32
	Names     map[string]string // group-key titles (vendors, statuses), from the caller
	Workflows []WorkflowRef
}

// Size of each kind of card.
var Size = map[NodeKind][2]float32{
	KindLead: {272, 104}, KindWorker: {248, 104}, KindSub: {176, 56}, KindChip: {136, 28},
	KindSummary: {280, 104}, KindStrip: {420, 48}, KindWf: {240, 72}, KindAdvisor: {272, 104},
}

type gaps struct{ main, cross, sub, tree, region float32 }

var gapsOf = map[Spacing]gaps{
	"compact":  {72, 16, 10, 48, 64},
	"spacious": {112, 32, 18, 80, 104},
}

func spacingOf(s Spacing) gaps {
	if g, ok := gapsOf[s]; ok {
		return g
	}
	return gapsOf["compact"]
}

// PAD, HEAD and TREE_HEAD of the web: a region's padding and head, a tree's head.
const (
	pad      = 32
	head     = 48
	treeHead = 40
)

// ── Sorting ───────────────────────────────────────────────

// Lively: running, starting, waiting, error or with approvals pending.
func Lively(a *client.Agent, approvals map[string]int) bool {
	switch a.Status {
	case client.StatusRunning, client.StatusStarting, client.StatusWaiting, client.StatusError:
		return true
	}
	return approvals[a.ID] > 0
}

func finished(s client.Status) bool {
	return s == client.StatusDone || s == client.StatusStopped || s == client.StatusIdle
}

// Rank is the attention rank: waiting for approval > error > running > idle > stopped > done.
func Rank(a *client.Agent, approvals map[string]int) int {
	switch {
	case a.Status == client.StatusWaiting || approvals[a.ID] > 0:
		return 0
	case a.Status == client.StatusError:
		return 1
	case a.Status == client.StatusRunning || a.Status == client.StatusStarting:
		return 2
	case a.Status == client.StatusIdle || a.Status == client.StatusQueued:
		return 3
	case a.Status == client.StatusStopped:
		// Waiting to be resumed, not finished work: a region of its own
		// (it read "Done" after agentd restarted, when every session is).
		return 4
	}
	return 5
}

// rankNames are the status regions, in rank order.
var rankNames = []string{"waiting", "error", "running", "idle", "stopped", "done"}

type keyed struct {
	key     string
	rank    int
	recent  int64
	name    string
	cost    float64
	created int64
	done    bool
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func keyedAgent(a *client.Agent, approvals map[string]int) keyed {
	return keyed{key: a.ID, rank: Rank(a, approvals), recent: ms(a.Updated), name: a.Name, cost: a.CostUSD, created: ms(a.Started), done: finished(a.Status)}
}

func keyedGroup(key, title string, list []*client.Agent, approvals map[string]int) keyed {
	list = working(list)
	r, recent, cost, created := 9, int64(0), 0.0, int64(math.MaxInt64)
	done := true
	for _, a := range list {
		r = min(r, Rank(a, approvals))
		recent = max(recent, ms(a.Updated))
		cost += a.CostUSD
		created = min(created, ms(a.Started))
		done = done && finished(a.Status)
	}
	if created == math.MaxInt64 {
		created = 0
	}
	return keyed{key: key, rank: r, recent: recent, name: title, cost: cost, created: created, done: done}
}

// localeCompare approximates JS's String.localeCompare: case folded
// first, then exact.
func localeCompare(a, b string) int {
	if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

func sign64(v int64) int {
	switch {
	case v < 0:
		return -1
	case v > 0:
		return 1
	}
	return 0
}

func signF(v float64) int {
	switch {
	case v < 0:
		return -1
	case v > 0:
		return 1
	}
	return 0
}

func cmpKeyed(mode SortMode, a, b keyed) int {
	d := 0
	switch mode {
	case SortAttention:
		d = a.rank - b.rank
		if d == 0 {
			d = sign64(b.recent - a.recent)
		}
	case SortRecent:
		d = sign64(b.recent - a.recent)
	case SortName:
		d = localeCompare(a.name, b.name)
	case SortCost:
		d = signF(b.cost - a.cost)
	case SortCreated:
		d = sign64(b.created - a.created)
	}
	if d != 0 {
		return d
	}
	if d = localeCompare(a.name, b.name); d != 0 {
		return d
	}
	return strings.Compare(a.key, b.key)
}

// SortAgents orders a flat list the board's way (timeline lanes, kanban cards).
func SortAgents(list []client.Agent, mode SortMode, approvals map[string]int) []client.Agent {
	out := append([]client.Agent(nil), list...)
	ks := make(map[string]keyed, len(out))
	for i := range out {
		ks[out[i].ID] = keyedAgent(&out[i], approvals)
	}
	sort.SliceStable(out, func(i, j int) bool { return cmpKeyed(mode, ks[out[i].ID], ks[out[j].ID]) < 0 })
	return out
}

// arrange orders items: pinned first, then (done trees last when
// sinkDone) the applied snapshot, then the newcomers in the wanted order.
// It records the wanted order in desired.
func arrange[T any](items []T, k func(T) keyed, mode SortMode, order map[string]int, pin []string, desired *[]string, sinkDone bool) []T {
	type kv struct {
		x T
		k keyed
	}
	ks := make([]kv, len(items))
	for i, x := range items {
		ks[i] = kv{x, k(x)}
	}
	pinIdx := func(key string) int {
		for i, p := range pin {
			if p == key {
				return i
			}
		}
		return math.MaxInt32
	}
	b2i := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	want := append([]kv(nil), ks...)
	sort.SliceStable(want, func(i, j int) bool {
		a, b := want[i].k, want[j].k
		if d := pinIdx(a.key) - pinIdx(b.key); d != 0 {
			return d < 0
		}
		if sinkDone {
			if d := b2i(a.done) - b2i(b.done); d != 0 {
				return d < 0
			}
		}
		return cmpKeyed(mode, a, b) < 0
	})
	for _, w := range want {
		*desired = append(*desired, w.k.key)
	}
	out := make([]T, len(want))
	if order == nil {
		for i, w := range want {
			out[i] = w.x
		}
		return out
	}
	wi := make(map[string]int, len(want))
	for i, w := range want {
		wi[w.k.key] = i
	}
	ord := func(key string) int {
		if v, ok := order[key]; ok {
			return v
		}
		return math.MaxInt32
	}
	sorted := append([]kv(nil), ks...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i].k.key, sorted[j].k.key
		if pa, pb := pinIdx(a), pinIdx(b); pa != pb {
			return pa < pb
		}
		if oa, ob := ord(a), ord(b); oa != ob {
			return oa < ob
		}
		return wi[a] < wi[b]
	})
	for i, s := range sorted {
		out[i] = s.x
	}
	return out
}

// ── Layout ────────────────────────────────────────────────

type tnode struct {
	n     *Node
	kids  []*tnode
	ext   float32
	depth int
}

// block is a laid-out piece in local coordinates: an open tree or a summary card.
type block struct {
	nodes                  []*Node
	edges                  []*Edge
	lines                  []*Line
	labels                 []*Label
	groups                 []*Group
	minX, minY, maxX, maxY float32
}

// statusOf: idle and queued share a rank; a group reads queued only when one is.
func statusOf(list []*client.Agent, approvals map[string]int) string {
	list = working(list)
	r := 5
	for _, a := range list {
		r = min(r, Rank(a, approvals))
	}
	if r == 3 {
		for _, a := range list {
			if a.Status == client.StatusQueued {
				return "queued"
			}
		}
		return "idle"
	}
	return []string{"waiting", "error", "running", "", "stopped", "done"}[r]
}

func bbox(b *block) {
	minX, minY := float32(math.Inf(1)), float32(math.Inf(1))
	maxX, maxY := float32(math.Inf(-1)), float32(math.Inf(-1))
	for _, n := range b.nodes {
		minX, minY = min(minX, n.X), min(minY, n.Y)
		maxX, maxY = max(maxX, n.X+n.W), max(maxY, n.Y+n.H)
	}
	b.minX, b.minY, b.maxX, b.maxY = minX, minY, maxX, maxY
}

func shift(b *block, ox, oy float32, into *block) {
	for _, n := range b.nodes {
		n.X += ox
		n.Y += oy
		into.nodes = append(into.nodes, n)
	}
	for _, e := range b.edges {
		e.X1 += ox
		e.X2 += ox
		e.Y1 += oy
		e.Y2 += oy
		into.edges = append(into.edges, e)
	}
	for _, l := range b.labels {
		l.X += ox
		l.Y += oy
		into.labels = append(into.labels, l)
	}
	for _, l := range b.lines {
		l.X1 += ox
		l.X2 += ox
		l.Y1 += oy
		l.Y2 += oy
		into.lines = append(into.lines, l)
	}
	for _, g := range b.groups {
		g.X += ox
		g.Y += oy
		into.groups = append(into.groups, g)
	}
}

// rows lays the trees of a region out in rows, in order.
func rows(blocks []*block, gap, rowMax float32) *block {
	out := &block{}
	var x, y, rowH, maxX float32
	for _, b := range blocks {
		w, h := b.maxX-b.minX, b.maxY-b.minY
		if x > 0 && x+w > rowMax {
			x = 0
			y += rowH + gap
			rowH = 0
		}
		shift(b, x-b.minX, y-b.minY, out)
		maxX = max(maxX, x+w)
		x += w + gap
		rowH = max(rowH, h)
	}
	out.maxX, out.maxY = maxX, y+rowH
	return out
}

type sz struct{ w, h float32 }
type pt struct{ x, y float32 }
type skySeg struct{ x, w, y float32 }

type skyResult struct {
	pos        []pt
	maxX, maxY float32
}

// skyPlace places boxes on a skyline, in order: each goes where it sits
// highest, left first, within maxW. Sizes include the gap.
func skyPlace(sizes []sz, gap, maxW float32) skyResult {
	sky := []skySeg{{0, maxW, 0}}
	var maxX, maxY float32
	pos := make([]pt, 0, len(sizes))
	inf := float32(math.Inf(1))
	for _, s0 := range sizes {
		w, h := s0.w, s0.h
		best := pt{0, inf}
		for _, s := range sky {
			if s.x+w > maxW && s.x > 0 {
				continue
			}
			var y float32
			for _, o := range sky {
				if o.x < s.x+w && o.x+o.w > s.x {
					y = max(y, o.y)
				}
			}
			if y < best.y-0.5 {
				best = pt{s.x, y}
			}
		}
		if best.y == inf {
			var top float32 = float32(math.Inf(-1))
			for _, s := range sky {
				top = max(top, s.y)
			}
			best = pt{0, top}
		}
		pos = append(pos, best)
		maxX = max(maxX, best.x+w-gap)
		maxY = max(maxY, best.y+h-gap)
		// Raise the skyline under the box.
		x0, x1 := best.x, best.x+w
		next := make([]skySeg, 0, len(sky)+2)
		for _, s := range sky {
			if s.x+s.w <= x0 || s.x >= x1 {
				next = append(next, s)
				continue
			}
			if s.x < x0 {
				next = append(next, skySeg{s.x, x0 - s.x, s.y})
			}
			if s.x+s.w > x1 {
				next = append(next, skySeg{x1, s.x + s.w - x1, s.y})
			}
		}
		next = append(next, skySeg{x0, x1 - x0, best.y + h})
		sort.SliceStable(next, func(i, j int) bool { return next[i].x < next[j].x })
		sky = sky[:0]
		for _, s := range next {
			if n := len(sky); n > 0 && sky[n-1].y == s.y && sky[n-1].x+sky[n-1].w == s.x {
				sky[n-1].w += s.w
			} else {
				sky = append(sky, s)
			}
		}
	}
	return skyResult{pos, maxX, maxY}
}

// narrowView is the width under which the view is a phone's: blocks stack
// in one column.
const narrowView = 600

// skyline packs blocks at the width whose result fits the view largest
// (the "fit" zoom), trying widths from the widest block to one row.
func skyline(blocks []*block, gap, maxW, viewW, viewH float32) *block {
	sizes := make([]sz, len(blocks))
	for i, b := range blocks {
		sizes[i] = sz{b.maxX - b.minX + gap, b.maxY - b.minY + gap}
	}
	best := skyPlace(sizes, gap, maxW)
	if viewW > 0 && viewW < narrowView && len(blocks) > 1 {
		// A phone's width: one column, read from the top down, at the
		// size the widest block allows.
		var widest float32
		for _, z := range sizes {
			widest = max(widest, z.w)
		}
		best = skyPlace(sizes, gap, widest+1)
	} else if viewW > 0 && viewH > 0 && len(blocks) > 1 {
		var widest, row float32
		for _, z := range sizes {
			widest = max(widest, z.w)
			row += z.w
		}
		// The fit's margins (fitView: 40 around, 64 under, the toolbar).
		vw, vh := max(1, viewW-80), max(1, viewH-104)
		score := func(r skyResult) float32 { return min(vw/max(1, r.maxX), vh/max(1, r.maxY)) }
		bs := score(best)
		for i := 0; i <= 32; i++ {
			r := skyPlace(sizes, gap, widest+(row-widest)*float32(i)/32+1)
			if sc := score(r); sc > bs*1.001 {
				best, bs = r, sc
			}
		}
	}
	out := &block{}
	for i, b := range blocks {
		shift(b, best.pos[i].x-b.minX, best.pos[i].y-b.minY, out)
	}
	out.maxX, out.maxY = best.maxX, best.maxY
	return out
}

// ordered is an insertion-ordered map of lists, as JS's Map.
type ordered[T any] struct {
	keys []string
	m    map[string][]T
}

func (o *ordered[T]) add(k string, v T) {
	if o.m == nil {
		o.m = map[string][]T{}
	}
	if _, ok := o.m[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.m[k] = append(o.m[k], v)
}

func (o *ordered[T]) ensure(k string) {
	if o.m == nil {
		o.m = map[string][]T{}
	}
	if _, ok := o.m[k]; !ok {
		o.keys = append(o.keys, k)
		o.m[k] = nil
	}
}

// Compute lays the graph out. prevIDs are the node ids of the layout on
// screen (nil for none): the others are marked IsNew.
func Compute(inp *Input, prevIDs map[string]bool) *Layout {
	approvals := inp.Approvals
	sp := spacingOf(inp.Spacing)
	var desired []string
	agents := make([]*client.Agent, len(inp.Agents))
	byAgent := make(map[string]*client.Agent, len(inp.Agents))
	for i := range inp.Agents {
		a := inp.Agents[i] // a copy: the layout keeps it
		agents[i] = &a
		byAgent[a.ID] = &a
	}
	taskByID := make(map[string]*client.Task, len(inp.Tasks))
	for i := range inp.Tasks {
		taskByID[inp.Tasks[i].ID] = &inp.Tasks[i]
	}
	pin := inp.PinTop

	// The filters: what they keep, plus those agents' ancestors (and their
	// tree's lead) as ghosts, for context.
	show := map[string]bool{} // id → ghost?
	for _, a := range agents {
		if inp.Keep != nil && !inp.Keep[a.ID] {
			continue
		}
		show[a.ID] = false
		var p *client.Agent
		if a.ParentID != "" {
			p = byAgent[a.ParentID]
		}
		for i := 0; p != nil && i < 12; i++ {
			if _, ok := show[p.ID]; !ok {
				show[p.ID] = true
			}
			if p.ParentID != "" {
				p = byAgent[p.ParentID]
			} else {
				p = nil
			}
		}
		if t := taskByID[a.TaskID]; t != nil && t.Lead != "" {
			if _, ok := show[t.Lead]; !ok && byAgent[t.Lead] != nil {
				show[t.Lead] = true
			}
		}
	}

	regionOf := func(a *client.Agent) string {
		// An advisor stays beside its lead, in the lead's region.
		if IsAdvisor(a) && a.ParentID != "" && byAgent[a.ParentID] != nil && !IsAdvisor(byAgent[a.ParentID]) {
			a = byAgent[a.ParentID]
		}
		switch inp.GroupBy {
		case ByDevice:
			if a.Device != "" {
				return a.Device
			}
			return inp.Hub
		case ByVendor:
			return a.Program
		case ByStatus:
			return rankNames[Rank(a, approvals)]
		}
		if t := taskByID[a.TaskID]; t != nil {
			return t.ProjectID
		}
		return ""
	}
	prefix := map[GroupBy]string{ByProject: "p:", ByDevice: "d:", ByVendor: "v:", ByStatus: "s:"}[inp.GroupBy]
	if prefix == "" {
		prefix = "p:"
	}
	groupBy := inp.GroupBy
	if groupBy == "" {
		groupBy = ByProject
	}
	var members ordered[*client.Agent]
	liveTasks := map[string]bool{}
	for _, a := range agents {
		if _, ok := show[a.ID]; !ok {
			continue
		}
		members.add(regionOf(a), a)
		liveTasks[a.TaskID] = true
	}
	// Workflows with no run now still show, as a card in their project.
	var idle []WorkflowRef
	if groupBy == ByProject && inp.Keep == nil {
		for _, f := range inp.Workflows {
			if f.TaskID == "" || !liveTasks[f.TaskID] {
				idle = append(idle, f)
			}
		}
	}
	for _, f := range idle {
		members.ensure(f.ProjectID)
	}
	projName := map[string]string{}
	for _, p := range inp.Projects {
		projName[p.ID] = p.Name
	}
	titleOf := func(k string) string {
		if t, ok := inp.Names[prefix+k]; ok {
			return t
		}
		if groupBy == ByProject {
			if n, ok := projName[k]; ok {
				return n
			}
		}
		if k == "" {
			return "—"
		}
		return k
	}
	var regionKeys []string
	if groupBy == ByStatus {
		for _, k := range rankNames {
			if _, ok := members.m[k]; ok {
				regionKeys = append(regionKeys, k)
			}
		}
	} else {
		regionKeys = arrange(members.keys, func(k string) keyed {
			return keyedGroup(prefix+k, titleOf(k), members.m[k], approvals)
		}, inp.Sort, inp.Order, pin, &desired, false)
	}

	var regions []*block
	for _, rkey := range regionKeys {
		list := members.m[rkey]
		gk := prefix + rkey
		open, ok := inp.Fold["g:"+gk]
		if !ok {
			open = true
		}
		region := &Group{Key: gk, Level: "region", Title: titleOf(rkey), Status: statusOf(list, approvals), Collapsed: !open,
			Agents: list, Pinned: contains(pin, gk)}
		for _, a := range list {
			region.Approvals += approvals[a.ID]
			region.Cost += a.CostUSD
		}
		R := &block{}
		var byTask ordered[*client.Agent]
		for _, a := range list {
			byTask.add(a.TaskID, a)
		}
		region.Trees = len(byTask.keys)
		if region.Collapsed {
			s := Size[KindStrip]
			R.nodes = append(R.nodes, &Node{ID: "sum:" + gk, Kind: KindStrip, W: s[0], H: s[1], Group: gk, Sum: gk})
			R.groups = append(R.groups, region)
			R.maxX, R.maxY = s[0], s[1]
			regions = append(regions, R)
			continue
		}
		tids := arrange(byTask.keys, func(tid string) keyed {
			title := tid
			if t := taskByID[tid]; t != nil {
				title = t.Title
			}
			return keyedGroup("t:"+tid, title, byTask.m[tid], approvals)
		}, inp.Sort, inp.Order, pin, &desired, true)
		var wfs []WorkflowRef
		for _, f := range idle {
			if f.ProjectID == rkey {
				wfs = append(wfs, f)
			}
		}
		build := func(closeAll bool) *block {
			var blocks []*block
			for _, tid := range tids {
				blocks = append(blocks, treeBlock(inp, tid, byTask.m[tid], gk, show, taskByID[tid], closeAll, &desired))
			}
			for _, f := range wfs {
				s := Size[KindWf]
				b := &block{}
				b.nodes = append(b.nodes, &Node{ID: "wf:" + f.ID, Kind: KindWf, Y: treeHead, W: s[0], H: s[1], Group: gk, Wf: f.ID})
				b.maxX, b.maxY = s[0], treeHead+s[1]
				blocks = append(blocks, b)
			}
			if len(blocks) == 0 {
				blocks = append(blocks, &block{maxX: Size[KindSummary][0], maxY: 40})
			}
			var widest float32
			for _, b := range blocks {
				widest = max(widest, b.maxX-b.minX)
			}
			vw := inp.ViewW
			if vw <= 0 {
				vw = 1400
			}
			return rows(blocks, sp.tree, max(widest, vw*1.1))
		}
		packed := build(false)
		// A project bigger than a screen shows its trees as summary cards
		// first (unless the person opened some, or chose "expand all").
		if inp.ViewW > 0 && inp.ViewH > 0 && len(byTask.keys) > 1 && (inp.Base == "auto" || inp.Base == "") &&
			(packed.maxX > inp.ViewW*1.15 || packed.maxY > inp.ViewH*1.4) {
			region.Big = true
			packed = build(true)
		}
		region.X, region.Y = -pad, -pad-head
		region.W, region.H = packed.maxX+2*pad, packed.maxY+2*pad+head
		shift(packed, 0, 0, R)
		R.groups = append(R.groups, region)
		R.minX, R.minY, R.maxX, R.maxY = region.X, region.Y, region.X+region.W, region.Y+region.H
		regions = append(regions, R)
	}

	var widest, area float32
	for _, r := range regions {
		widest = max(widest, r.maxX-r.minX)
		area += (r.maxX - r.minX + sp.region) * (r.maxY - r.minY + sp.region)
	}
	// Pack the regions to the viewport's shape, so "fit" fills the panel.
	aspect := float32(1.6)
	if inp.ViewH > 0 {
		aspect = min(2.5, max(0.8, inp.ViewW/inp.ViewH))
	}
	all := skyline(regions, sp.region, max(widest, float32(math.Sqrt(float64(area*aspect)))*1.2), inp.ViewW, inp.ViewH)

	// A team split across regions: link each segment's root to its parent
	// in the other region, dashed.
	{
		at := make(map[string]*Node, len(all.nodes))
		for _, n := range all.nodes {
			at[n.ID] = n
		}
		has := map[string]bool{}
		for _, e := range all.edges {
			has[e.To] = true
		}
		devOf := func(a *client.Agent) string {
			if a == nil {
				return ""
			}
			if a.Device != "" {
				return a.Device
			}
			return inp.Hub
		}
		for _, n := range all.nodes {
			a := n.Agent
			if a == nil || has[n.ID] {
				continue
			}
			lead := ""
			if t := taskByID[a.TaskID]; t != nil {
				lead = t.Lead
			}
			pid := a.ParentID
			if pid == "" && lead != "" && lead != a.ID && a.Role != client.RoleLead {
				pid = lead
			}
			p := at[pid]
			if pid == "" || p == nil || p.Group == n.Group {
				continue
			}
			net := devOf(p.Agent) != devOf(a)
			e := &Edge{ID: "x:" + n.ID, Kind: "dispatch", From: p.ID, To: n.ID, Net: net, Cross: true}
			switch {
			case p.X+p.W <= n.X:
				e.H, e.X1, e.Y1, e.X2, e.Y2 = true, p.X+p.W, p.Y+p.H/2, n.X, n.Y+n.H/2
			case n.X+n.W <= p.X:
				e.H, e.X1, e.Y1, e.X2, e.Y2 = true, p.X, p.Y+p.H/2, n.X+n.W, n.Y+n.H/2
			case p.Y < n.Y:
				e.X1, e.Y1, e.X2, e.Y2 = p.X+p.W/2, p.Y+p.H, n.X+n.W/2, n.Y
			default:
				e.X1, e.Y1, e.X2, e.Y2 = p.X+p.W/2, p.Y, n.X+n.W/2, n.Y+n.H
			}
			all.edges = append(all.edges, e)
		}
	}
	if prevIDs != nil {
		for _, n := range all.nodes {
			if !prevIDs[n.ID] {
				n.IsNew = true
			}
		}
	}
	// The drawn extent: every card and region (heads included).
	bx0, by0 := float32(math.Inf(1)), float32(math.Inf(1))
	bx1, by1 := float32(math.Inf(-1)), float32(math.Inf(-1))
	ext := func(x, y, w, h float32) {
		bx0, by0 = min(bx0, x), min(by0, y)
		bx1, by1 = max(bx1, x+w), max(by1, y+h)
	}
	for _, n := range all.nodes {
		ext(n.X, n.Y, n.W, n.H)
	}
	for _, g := range all.groups {
		if g.Level == "region" {
			ext(g.X, g.Y, g.W, g.H)
		}
	}
	L := &Layout{Nodes: all.nodes, Edges: all.edges, Lines: all.lines, Labels: all.labels, Groups: all.groups, Desired: desired,
		ByID: make(map[string]*Node, len(all.nodes)), GroupByKey: make(map[string]*Group, len(all.groups))}
	if len(all.nodes) > 0 && !math.IsInf(float64(bx0), 0) {
		L.Bounds = Rect{bx0, by0, max(1, bx1-bx0), max(1, by1-by0)}
	} else {
		L.Bounds = Rect{0, 0, 1, 1}
	}
	for _, n := range all.nodes {
		L.ByID[n.ID] = n
	}
	for _, g := range all.groups {
		L.GroupByKey[g.Key] = g
	}
	return L
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// treeBlock is one task's team: its tree, or its summary card when folded.
func treeBlock(inp *Input, tid string, list []*client.Agent, rk string, show map[string]bool, task *client.Task, closeAll bool, desired *[]string) *block {
	approvals := inp.Approvals
	sp := spacingOf(inp.Spacing)
	lr := inp.Dir != "tb"
	// A tree can show in several regions (a team across machines, grouped
	// by machine): its key names the region; folding and pinning go by the
	// task.
	base := "t:" + tid
	tk := base
	if inp.GroupBy != ByProject && inp.GroupBy != "" {
		tk = base + "@" + rk
	}
	devOf := func(a *client.Agent) string {
		if a == nil {
			return ""
		}
		if a.Device != "" {
			return a.Device
		}
		return inp.Hub
	}
	B := &block{}
	anyLively := false
	for _, a := range list {
		anyLively = anyLively || Lively(a, approvals)
	}
	var dflt bool
	switch {
	case inp.Base == "open":
		dflt = true
	case inp.Base == "closed":
		dflt = false
	case closeAll:
		dflt = false
	default:
		dflt = anyLively
	}
	open, ok := inp.Fold["g:"+base]
	if !ok {
		open = dflt
	}
	title := tid
	if task != nil {
		title = task.Title
	}
	tree := &Group{Key: tk, Level: "tree", Title: title, Status: statusOf(list, approvals), Collapsed: !open,
		Agents: list, TaskID: tid, Pinned: contains(inp.PinTop, base)}
	for _, a := range list {
		tree.Approvals += approvals[a.ID]
		tree.Cost += a.CostUSD
	}
	B.groups = append(B.groups, tree)
	if !open {
		s := Size[KindSummary]
		B.nodes = append(B.nodes, &Node{ID: "sum:" + tk, Kind: KindSummary, W: s[0], H: s[1], Group: rk, Sum: tk})
		tree.W, tree.H = s[0], s[1]
		B.maxX, B.maxY = s[0], s[1]
		return B
	}

	// A loop's rounds chain one after another; past the last two, the
	// finished earlier ones fold into a "+N rounds" chip at the chain's head.
	var rounds []*client.Agent
	for _, a := range list {
		if a.Iteration > 0 {
			rounds = append(rounds, a)
		}
	}
	sort.SliceStable(rounds, func(i, j int) bool { return rounds[i].Iteration < rounds[j].Iteration })
	roundsOpen, ok := inp.Fold["l:"+base]
	if !ok {
		roundsOpen = inp.Base == "open"
	}
	var folded []*client.Agent
	if !roundsOpen && len(rounds) > 3 {
		for _, a := range rounds[:len(rounds)-2] {
			if finished(a.Status) && !Lively(a, approvals) {
				folded = append(folded, a)
			}
		}
	}
	foldedIDs := map[string]bool{}
	for _, a := range folded {
		foldedIDs[a.ID] = true
	}
	if len(folded) > 0 {
		var kept []*client.Agent
		for _, a := range list {
			if !foldedIDs[a.ID] {
				kept = append(kept, a)
			}
		}
		list = kept
	}

	// The team's advisor is no part of the tree: it goes beside the lead
	// (below it left to right, to its right top down), after the tree is
	// laid out. Without its lead here, it is a card of its own.
	var advisors []*client.Agent
	if w := working(list); len(w) < len(list) {
		for _, a := range list {
			if IsAdvisor(a) {
				advisors = append(advisors, a)
			}
		}
		list = w
	}
	inGroup := map[string]bool{}
	for _, a := range list {
		inGroup[a.ID] = true
	}
	lead := ""
	if task != nil && task.Lead != "" && inGroup[task.Lead] {
		lead = task.Lead
	} else {
		for _, a := range list {
			if a.Role == client.RoleLead {
				lead = a.ID
				break
			}
		}
	}
	if lead == "" {
		list = append(list, advisors...)
		advisors = nil
	}
	parentOf := func(a *client.Agent) string {
		if a.ParentID != "" && inGroup[a.ParentID] && a.ParentID != a.ID {
			return a.ParentID
		}
		if lead != "" && a.ID != lead && a.Role != client.RoleLead {
			return lead
		}
		return ""
	}
	var kidsOf ordered[*client.Agent]
	var roots []*client.Agent
	for _, a := range list {
		if p := parentOf(a); p != "" {
			kidsOf.add(p, a)
		} else {
			roots = append(roots, a)
		}
	}
	leadness := func(a *client.Agent) int {
		if a.Role == client.RoleLead {
			return 0
		}
		return 1
	}
	sort.SliceStable(roots, func(i, j int) bool {
		a, b := roots[i], roots[j]
		if a.ID == lead {
			return b.ID != lead
		}
		if b.ID == lead {
			return false
		}
		return leadness(a) < leadness(b)
	})
	kindOf := func(a *client.Agent, root bool) NodeKind {
		switch {
		case a.Role == client.RoleSubagent:
			return KindSub
		case IsAdvisor(a):
			return KindAdvisor
		case root && (a.Role == client.RoleLead || a.ID == lead):
			return KindLead
		}
		return KindWorker
	}
	seen := map[string]bool{}
	keyedA := func(a *client.Agent) keyed { return keyedAgent(a, approvals) }
	var build func(a *client.Agent, root bool, depth int) *tnode
	build = func(a *client.Agent, root bool, depth int) *tnode {
		seen[a.ID] = true
		kind := kindOf(a, root)
		s := Size[kind]
		parent := ""
		if !root {
			parent = parentOf(a)
		}
		_, pinned := inp.Offsets[a.ID]
		n := &Node{ID: a.ID, Kind: kind, W: s[0], H: s[1], Group: rk, Agent: a, Parent: parent, Ghost: show[a.ID], Pinned: pinned}
		node := &tnode{n: n, depth: depth}
		var kids []*client.Agent
		for _, k := range kidsOf.m[a.ID] {
			if !seen[k.ID] {
				kids = append(kids, k)
			}
		}
		// Sub-agents fold: by default the finished ones go into the chip.
		var subs []*client.Agent
		for _, k := range kids {
			if k.Role == client.RoleSubagent {
				subs = append(subs, k)
			}
		}
		ov, hasOv := inp.Fold["a:"+a.ID]
		if !hasOv {
			switch inp.Base {
			case "open":
				ov, hasOv = true, true
			case "closed":
				ov, hasOv = false, true
			}
		}
		shownSubs := map[string]bool{}
		for _, s := range subs {
			if (hasOv && ov) || (!hasOv && (!finished(s.Status) || Lively(s, approvals))) {
				shownSubs[s.ID] = true
			}
		}
		var shown []*client.Agent
		for _, k := range kids {
			if k.Role != client.RoleSubagent || shownSubs[k.ID] {
				shown = append(shown, k)
			}
		}
		sorted := arrange(shown, keyedA, inp.Sort, inp.Order, nil, desired, false)
		// Workers before sub-agents, each in the sort order.
		sort.SliceStable(sorted, func(i, j int) bool {
			return sorted[i].Role != client.RoleSubagent && sorted[j].Role == client.RoleSubagent
		})
		for _, k := range sorted {
			node.kids = append(node.kids, build(k, false, depth+1))
		}
		for _, k := range subs {
			seen[k.ID] = true // folded ones too: not roots
		}
		if hidden := len(subs) - len(shownSubs); hidden > 0 {
			c := Size[KindChip]
			node.kids = append(node.kids, &tnode{n: &Node{ID: "chip:" + a.ID, Kind: KindChip, W: c[0], H: c[1], Group: rk, Parent: a.ID, Hidden: hidden}, depth: depth + 1})
		}
		return node
	}
	var trees []*tnode
	for _, r := range roots {
		trees = append(trees, build(r, true, 0))
	}
	for _, a := range list {
		if !seen[a.ID] {
			trees = append(trees, build(a, true, 0)) // cycles
		}
	}
	if len(folded) > 0 {
		var first *client.Agent
		for _, a := range rounds {
			if !foldedIDs[a.ID] {
				first = a
				break
			}
		}
		i := -1
		for j, t := range trees {
			if first != nil && t.n.ID == first.ID {
				i = j
				break
			}
		}
		if i >= 0 {
			var deepen func(x *tnode)
			deepen = func(x *tnode) {
				x.depth++
				for _, k := range x.kids {
					deepen(k)
				}
			}
			deepen(trees[i])
			c := Size[KindChip]
			trees[i] = &tnode{n: &Node{ID: "chip:rounds:" + tid, Kind: KindChip, W: c[0], H: c[1], Group: rk, Rounds: base, Hidden: len(folded)}, kids: []*tnode{trees[i]}}
		}
	}

	// Layered tidy tree: each depth is a column (rows, top down) as wide
	// as its widest node; along the other axis a subtree takes the room of
	// its children or of itself, whichever is more, and centres on them.
	mainOf := func(n *Node) float32 {
		if lr {
			return n.W
		}
		return n.H
	}
	crossOf := func(n *Node) float32 {
		if lr {
			return n.H
		}
		return n.W
	}
	gapOf := func(n *Node) float32 {
		if n.Kind == KindSub || n.Kind == KindChip {
			return sp.sub
		}
		return sp.cross
	}
	var depthSize []float32
	var walk func(x *tnode)
	walk = func(x *tnode) {
		for len(depthSize) <= x.depth {
			depthSize = append(depthSize, 0)
		}
		depthSize[x.depth] = max(depthSize[x.depth], mainOf(x.n))
		for _, k := range x.kids {
			walk(k)
		}
	}
	for _, t := range trees {
		walk(t)
	}
	if len(advisors) > 0 && len(depthSize) > 0 {
		s := Size[KindAdvisor]
		if lr {
			depthSize[0] = max(depthSize[0], s[0])
		} else {
			depthSize[0] = max(depthSize[0], s[1])
		}
	}
	depthPos := make([]float32, max(1, len(depthSize)))
	for d := 1; d < len(depthSize); d++ {
		depthPos[d] = depthPos[d-1] + depthSize[d-1] + sp.main
	}
	var measure func(x *tnode) float32
	measure = func(x *tnode) float32 {
		if len(x.kids) == 0 {
			x.ext = crossOf(x.n)
			return x.ext
		}
		var s float32
		for i, k := range x.kids {
			s += measure(k)
			if i > 0 {
				s += gapOf(k.n)
			}
		}
		x.ext = max(crossOf(x.n), s)
		return x.ext
	}
	var place func(x *tnode, start, dx, dy float32)
	place = func(x *tnode, start, dx, dy float32) {
		if x.n.Agent != nil {
			if off, ok := inp.Offsets[x.n.ID]; ok {
				dx += off.X
				dy += off.Y
			}
		}
		c := start + (x.ext-crossOf(x.n))/2
		m := depthPos[x.depth]
		if lr {
			x.n.X, x.n.Y = m+dx, c+dy+treeHead
		} else {
			x.n.X, x.n.Y = c+dx, m+dy+treeHead
		}
		B.nodes = append(B.nodes, x.n)
		if len(x.kids) == 0 {
			return
		}
		var kw float32
		for i, k := range x.kids {
			kw += k.ext
			if i > 0 {
				kw += gapOf(k.n)
			}
		}
		s := start + (x.ext-kw)/2
		for _, k := range x.kids {
			place(k, s, dx, dy)
			s += k.ext + gapOf(k.n)
		}
		p := x.n
		workers := 0
		for _, k := range x.kids {
			kind := "sub"
			if k.n.Kind == KindWorker || k.n.Kind == KindLead {
				kind = "dispatch"
			}
			if k.n.Kind == KindWorker {
				workers++
			}
			net := k.n.Agent != nil && devOf(p.Agent) != devOf(k.n.Agent)
			e := &Edge{ID: "e:" + k.n.ID, Kind: kind, From: p.ID, To: k.n.ID, Net: net}
			if lr {
				e.H, e.X1, e.Y1, e.X2, e.Y2 = true, p.X+p.W, p.Y+p.H/2, k.n.X, k.n.Y+k.n.H/2
			} else {
				e.X1, e.Y1, e.X2, e.Y2 = p.X+p.W/2, p.Y+p.H, k.n.X+k.n.W/2, k.n.Y
			}
			B.edges = append(B.edges, e)
		}
		if p.Kind == KindLead && workers > 0 {
			if lr {
				B.labels = append(B.labels, &Label{ID: "l:" + p.ID, X: p.X + p.W + 10, Y: p.Y + p.H/2 - 30, N: workers})
			} else {
				B.labels = append(B.labels, &Label{ID: "l:" + p.ID, X: p.X + p.W/2 + 12, Y: p.Y + p.H + 14, N: workers})
			}
		}
	}
	// The advisor beside its lead: at the lead's level, after it along the
	// other axis (the lead's level holds only the lead, so the room is
	// free within its tree; past it, the next tree moves on).
	beside := func(ld *Node, leadCross float32, a *client.Agent) float32 {
		s := Size[KindAdvisor]
		_, pinned := inp.Offsets[a.ID]
		n := &Node{ID: a.ID, Kind: KindAdvisor, W: s[0], H: s[1], Group: rk, Agent: a, Parent: ld.ID, Ghost: show[a.ID], Pinned: pinned}
		off := inp.Offsets[a.ID]
		var cross float32
		if lr {
			cross = leadCross + ld.H + sp.cross
			n.X, n.Y = ld.X+(ld.W-n.W)/2+off.X, ld.Y+ld.H+sp.cross+off.Y
		} else {
			cross = leadCross + ld.W + sp.cross
			n.X, n.Y = ld.X+ld.W+sp.cross+off.X, ld.Y+(ld.H-n.H)/2+off.Y
		}
		B.nodes = append(B.nodes, n)
		e := &Edge{ID: "e:" + a.ID, Kind: "advise", From: ld.ID, To: a.ID, Net: devOf(ld.Agent) != devOf(a)}
		if lr {
			e.X1, e.Y1, e.X2, e.Y2 = ld.X+ld.W/2, ld.Y+ld.H, n.X+n.W/2, n.Y
		} else {
			e.H, e.X1, e.Y1, e.X2, e.Y2 = true, ld.X+ld.W, ld.Y+ld.H/2, n.X, n.Y+n.H/2
		}
		B.edges = append(B.edges, e)
		return cross + crossOf(n)
	}
	var at float32
	for _, x := range trees {
		measure(x)
		start := at
		place(x, at, 0, 0)
		at += x.ext + sp.tree
		if x.n.ID == lead && len(advisors) > 0 {
			ld, cross := x.n, start+(x.ext-crossOf(x.n))/2
			for _, a := range advisors {
				end := beside(ld, cross, a)
				ld, cross = B.nodes[len(B.nodes)-1], end-crossOf(B.nodes[len(B.nodes)-1])
				at = max(at, end+sp.tree)
			}
			advisors = nil
		}
	}
	// A lead folded into a loop's chip: its advisor is a card of its own.
	for _, a := range advisors {
		s := Size[KindAdvisor]
		n := &Node{ID: a.ID, Kind: KindAdvisor, W: s[0], H: s[1], Group: rk, Agent: a, Ghost: show[a.ID]}
		if lr {
			n.X, n.Y = 0, at+treeHead
		} else {
			n.X, n.Y = at, treeHead
		}
		B.nodes = append(B.nodes, n)
		at += crossOf(n) + sp.tree
	}

	// The latest team message between two agents both on the graph: along
	// their edge when one is the other's parent, else as an arc.
	if len(inp.Messages) > 0 {
		nodeAt := make(map[string]*Node, len(B.nodes))
		for _, n := range B.nodes {
			nodeAt[n.ID] = n
		}
		for i := len(inp.Messages) - 1; i >= 0; i-- {
			m := inp.Messages[i]
			if m.TaskID != tid || m.From == m.To {
				continue
			}
			a, b := nodeAt[m.From], nodeAt[m.To]
			if a == nil || b == nil {
				continue
			}
			var down, up *Edge
			for _, e := range B.edges {
				if down == nil && e.From == m.From && e.To == m.To {
					down = e
				}
				if up == nil && e.From == m.To && e.To == m.From {
					up = e
				}
			}
			if e := down; e != nil || up != nil {
				if e == nil {
					e = up
					e.Flow = -1
				} else {
					e.Flow = 1
				}
				e.Time, e.Text = m.Time, m.Text
				break
			}
			var same bool
			if lr {
				same = abs32(a.X-b.X) < 40
			} else {
				same = abs32(a.Y-b.Y) < 40
			}
			net := devOf(a.Agent) != devOf(b.Agent)
			l := &Line{ID: "m:" + tk, From: m.From, To: m.To, Text: m.Text, Time: m.Time, Net: net}
			switch {
			case same && lr:
				u, d := a, b
				if a.Y > b.Y {
					u, d = b, a
				}
				l.X1, l.Y1, l.X2, l.Y2, l.Side = u.X+u.W, u.Y+u.H/2, d.X+d.W, d.Y+d.H/2, "right"
			case same:
				le, ri := a, b
				if a.X > b.X {
					le, ri = b, a
				}
				l.X1, l.Y1, l.X2, l.Y2, l.Side = le.X+le.W/2, le.Y, ri.X+ri.W/2, ri.Y, "up"
			default:
				l.X1, l.Y1, l.X2, l.Y2, l.Side = a.X+a.W/2, a.Y+a.H/2, b.X+b.W/2, b.Y+b.H/2, "none"
			}
			B.lines = append(B.lines, l)
			break
		}
	}
	bbox(B)
	B.minY = min(B.minY, 0)
	if lr {
		B.maxX += 64 // room for the message arcs on the right
	}
	tree.X, tree.Y, tree.W, tree.H = B.minX, B.minY, B.maxX-B.minX, B.maxY-B.minY
	return B
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func hit(r Rect, x, y, w, h float32) bool {
	return x < r.X+r.W && x+w > r.X && y < r.Y+r.H && y+h > r.Y
}

// Culled is what intersects a world rectangle.
type Culled struct {
	Nodes  []*Node
	Edges  []*Edge
	Lines  []*Line
	Labels []*Label
	Groups []*Group
}

// Cull returns what intersects a world rectangle: the viewport plus a margin.
func (L *Layout) Cull(r Rect) Culled {
	var c Culled
	for _, n := range L.Nodes {
		if hit(r, n.X, n.Y, n.W, n.H) {
			c.Nodes = append(c.Nodes, n)
		}
	}
	for _, e := range L.Edges {
		if hit(r, min(e.X1, e.X2), min(e.Y1, e.Y2), abs32(e.X2-e.X1)+1, abs32(e.Y2-e.Y1)+1) {
			c.Edges = append(c.Edges, e)
		}
	}
	for _, l := range L.Lines {
		if hit(r, min(l.X1, l.X2)-80, min(l.Y1, l.Y2)-80, abs32(l.X2-l.X1)+160, abs32(l.Y2-l.Y1)+160) {
			c.Lines = append(c.Lines, l)
		}
	}
	for _, l := range L.Labels {
		if hit(r, l.X, l.Y, 160, 24) {
			c.Labels = append(c.Labels, l)
		}
	}
	for _, g := range L.Groups {
		if !g.Collapsed && hit(r, g.X, g.Y, g.W, g.H) {
			c.Groups = append(c.Groups, g)
		}
	}
	return c
}

// Subtree lists a node and its descendants in the layout (for dragging a subtree).
func (L *Layout) Subtree(id string) []string {
	kids := map[string][]string{}
	for _, n := range L.Nodes {
		if n.Parent != "" {
			kids[n.Parent] = append(kids[n.Parent], n.ID)
		}
	}
	var out []string
	stack := []string{id}
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		out = append(out, x)
		stack = append(stack, kids[x]...)
	}
	return out
}
