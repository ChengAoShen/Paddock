package graph

// The graph's layout and sort, a faithful port of
// frontend/src/pages/canvas_layout.ts: pure functions, no UI, so they run
// anywhere (a goroutine, a test, a benchmark).
//
// Regions (a project, a machine, a vendor or a status) hold trees — one per
// task: lead → workers → sub-agents — laid out as layered tidy trees with
// nodes of different sizes, left to right (or top down). Trees sit in rows
// inside their region, regions in columns: both are decided once and
// remembered (Input.Place, place.go), so that a fold moves only what is
// under it. Order follows the sort mode but only changes when the caller
// applies a new order snapshot (Input.Order), so the graph doesn't jump.
// Manual drags are offsets from the automatic position that carry a node's
// subtree along; the tree's block grows to hold them, so other trees keep
// clear.

import (
	"math"
	"slices"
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
	SortManual    SortMode = "manual" // the person's own (Prefs.Manual)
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
	Finished   bool   // chip: the sub-agents it stands for are all over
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
	// Solo: a tree of one agent (with its sub-agents): its card is the
	// tree, always open, with no title of its own over it (it said the
	// same name twice, and opened in two steps).
	Solo bool
}

// Rect is a rectangle in world coordinates.
type Rect struct{ X, Y, W, H float32 }

// Layout is the laid-out graph.
type Layout struct {
	Nodes  []*Node
	Edges  []*Edge
	Lines  []*Line
	Labels []*Label
	Groups []*Group
	Bounds Rect
	// Home is what the first view frames when all of it would show too
	// small (camera.go, autoFit): the bounds, or, when a project bigger
	// than the view folded its teams, the team kept open (Kept).
	Home       Rect
	Kept       string // that team's tree key ("t:<task id>"), or ""
	ByID       map[string]*Node
	GroupByKey map[string]*Group
	// Desired is the order the sort mode wants (region and tree keys,
	// agent ids), for the caller to apply as the next snapshot when it's
	// a good moment.
	Desired []string
	// Place is where all of it is, for the next layout (Input.Place). At
	// are the rectangles of the regions (by key), of their trees (slotKey)
	// and of the columns (colKey).
	Place *Place
	At    map[string]Rect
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
	Place     *Place         // where things are; nil: decided anew
	Own       *Arranged      // the person's order, for a Place decided anew; nil: the sort's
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
	Peek      map[string]bool // sub-agents shown whatever their parent's fold (not saved)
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
	// homeHead is the room the first view leaves above a kept-open team
	// (Layout.Home): its title, clear of the region's head over it.
	homeHead = 56
)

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

	place, at := inp.Place.clone(), map[string]Rect{}
	own := inp.Own
	if own == nil {
		own = &Arranged{}
	}
	blocks := map[string]*block{} // the regions
	kept, anyOpen := "", false
	for _, rkey := range regionKeys {
		list := members.m[rkey]
		gk := prefix + rkey
		open, ok := inp.Fold["g:"+gk]
		if !ok {
			open = true
		}
		region := &Group{Key: gk, Level: "region", Title: titleOf(rkey), Status: statusOf(list, approvals), Collapsed: !open,
			Agents: list, Pinned: slices.Contains(pin, gk)}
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
			region.W, region.H = s[0], s[1]
			R.groups = append(R.groups, region)
			R.maxX, R.maxY = s[0], s[1]
			blocks[gk] = R
			continue
		}
		tids := arrange(byTask.keys, func(tid string) keyed {
			title := tid
			if t := taskByID[tid]; t != nil {
				title = t.Title
			}
			if n := inp.Names["t:"+tid]; n != "" {
				title = n
			}
			return keyedGroup("t:"+tid, title, byTask.m[tid], approvals)
		}, inp.Sort, inp.Order, pin, &desired, true)
		var wfs []WorkflowRef
		for _, f := range idle {
			if f.ProjectID == rkey {
				wfs = append(wfs, f)
			}
		}
		vw := inp.ViewW
		if vw <= 0 {
			vw = 1400
		}
		slots := map[string]Rect{}
		var rows [][]Slot
		build := func(closeAll bool) *block {
			trees := map[string]*block{}
			var keys []string
			for _, tid := range tids {
				k := "t:" + tid
				trees[k] = treeBlock(inp, tid, byTask.m[tid], gk, show, taskByID[tid], closeAll && k != place.Keep, &desired)
				keys = append(keys, k)
			}
			for _, f := range wfs {
				s := Size[KindWf]
				b := &block{}
				b.nodes = append(b.nodes, &Node{ID: "wf:" + f.ID, Kind: KindWf, Y: treeHead, W: s[0], H: s[1], Group: gk, Wf: f.ID})
				b.maxX, b.maxY = s[0], treeHead+s[1]
				trees["wf:"+f.ID] = b
				keys = append(keys, "wf:"+f.ID)
			}
			if len(keys) == 0 {
				return &block{maxX: Size[KindSummary][0], maxY: 40}
			}
			rows = placeRows(place.Rows[gk], own.Rows[gk], keys, trees, sp.tree, vw*1.1)
			return layRows(rows, trees, sp.tree, func(k string, r Rect) { slots[slotKey(gk, k)] = r })
		}
		big, decided := place.Big[gk]
		packed := build(big)
		// A project bigger than a screen shows its trees as summary cards
		// first (unless the person opened some, or chose "expand all").
		// A board of summaries only tells nobody anything: while no team is
		// open, the first (one with something running or waiting for the
		// person, if any) stays open, and the first view frames it. It is
		// decided as the region is placed: opening or folding one tree
		// folds or opens no other.
		if !decided {
			big = inp.ViewW > 0 && inp.ViewH > 0 && len(byTask.keys) > 1 && (inp.Base == "auto" || inp.Base == "") &&
				(packed.maxX > inp.ViewW*1.15 || packed.maxY > inp.ViewH*1.4)
			place.Big[gk] = big
			if big {
				if !anyOpen && place.Keep == "" {
					keep := tids[0]
					for _, tid := range tids {
						if lively(byTask.m[tid], approvals) {
							keep = tid
							break
						}
					}
					place.Keep = "t:" + keep
				}
				packed = build(true)
			}
		}
		region.Big = big
		if len(rows) > 0 {
			place.Rows[gk] = rows
		}
		if big {
			for _, gr := range packed.groups {
				if gr.Level == "tree" && "t:"+gr.TaskID == place.Keep && !gr.Collapsed {
					kept = gr.Key
				}
			}
		}
		for _, gr := range packed.groups {
			anyOpen = anyOpen || gr.Level == "tree" && !gr.Collapsed
		}
		region.X, region.Y = -pad, -pad-head
		region.W, region.H = packed.maxX+2*pad, packed.maxY+2*pad+head
		for k, r := range slots {
			at[k] = r // in the region, until that is placed
		}
		shift(packed, 0, 0, R)
		R.groups = append(R.groups, region)
		R.minX, R.minY, R.maxX, R.maxY = region.X, region.Y, region.X+region.W, region.Y+region.H
		blocks[gk] = R
	}

	var keys []string
	for _, k := range regionKeys {
		keys = append(keys, prefix+k)
	}
	place.Cols = placeCols(place.Cols, own.Cols, keys, blocks, sp.region, inp.ViewW, inp.ViewH)
	all := layCols(place.Cols, blocks, sp.region, func(k string, r Rect) { at[k] = r })
	for k, r := range at {
		if region, _, ok := strings.Cut(k, slotSep); ok {
			o := at[region]
			at[k] = Rect{o.X + pad + r.X, o.Y + pad + head + r.Y, r.W, r.H}
		}
	}
	for k := range place.Rows { // of regions that are gone
		if blocks[k] == nil {
			delete(place.Rows, k)
			delete(place.Big, k)
		}
	}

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
	L := &Layout{Nodes: all.nodes, Edges: all.edges, Lines: all.lines, Labels: all.labels, Groups: all.groups, Desired: desired, Place: place, At: at,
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
	L.Home = L.Bounds
	if g := L.GroupByKey[kept]; g != nil {
		// with room above for its title, under the region's head
		L.Home, L.Kept = Rect{g.X, g.Y - homeHead, g.W, g.H + homeHead}, kept
	}
	return L
}

// lively: one of the agents is running or waiting for the person.
func lively(list []*client.Agent, approvals map[string]int) bool {
	for _, a := range list {
		if Lively(a, approvals) {
			return true
		}
	}
	return false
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
