// Package graph is the Graph view of the Team board, the native port of
// frontend/src/pages/canvas.tsx (and canvas_nodes.tsx, canvas_edges.tsx,
// canvas_layout.ts): one global agent map — each project a region, each
// task's team a tree in it — on a surface that pans and zooms.
//
// The board page builds it, below its own toolbar:
//
//	graph.View(c, p, agents) // agents: those the board's filters keep
//
// View fills the room its parent gives it (it grows), and keeps the top 80
// DIPs (64 on a phone) for the board's toolbar floating over it: the
// first view fits the work below it, and the view only moves while a
// card's centre stays below it. The rest of the workspace (tasks,
// messages, approvals, machines) comes from p.Workspace().
//
// The board's toolbar drives it through the package's state:
// CurrentPrefs / SetPrefs (group, sort, direction, spacing, folding),
// Tidy, QuickFold, LayoutMenu (the toolbar's layout popover), and SetSearch
// for the search field.
//
// Pan with a drag on the background, the wheel or the touchpad; zoom with
// a pinch, Ctrl/Cmd + wheel, Cmd +/−/0/1 or the corner control. Cards show
// more as the view zooms in (far, mid, normal, near). A click selects an
// agent and shows its side panel (panel.go), a double click opens its
// session, ⌘-click opens it beside, a drag moves it (and its
// subtree), a right click opens its menu, and a line dragged from its
// handle to another card puts the agent under that one (link.go). Layout
// changes animate, but not the first placement.
package graph

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/addagent"
)

var errUnsupported = errors.New(nui.T("Not supported by this data source"))

const (
	minK, maxK = 0.1, 2.5
	// phoneMinFit is the smallest size a phone's first view shows the
	// graph at: below it the cards' names no longer read.
	phoneMinFit  = 0.7
	minimapAt    = 12
	reorderAfter = 3500 * time.Millisecond
	freshFor     = 1200 * time.Millisecond
	glide        = 450 * time.Millisecond
	hoverDelay   = 550 * time.Millisecond
	openDelay    = 330 * time.Millisecond
)

func clampK(k float32) float32 { return min(maxK, max(minK, k)) }

// Lod is a level of detail.
type Lod int

const (
	LodFar Lod = iota
	LodMid
	LodNormal
	LodNear
)

const (
	// midBelow is where a card shows its three lines (name, model, what
	// it is doing): from 55 %, where its text, held at 11 px on screen,
	// still fits the card's box (with tightBelow's closer lines); below
	// it, the icon and name alone. The box is the same at every level.
	midBelow = 0.55
	// tightBelow: between midBelow and it, the cards' lines sit closer.
	tightBelow = 0.7
	// fitFloor is the smallest zoom the page's own fit takes (a person's
	// "Fit" goes below it): the board opens with the cards' lines showing,
	// and a board too large for it is panned instead.
	fitFloor = 0.6
	// lodFade is how long a card's content takes to show at a new level.
	lodFade = 160 * time.Millisecond
)

// LodOf is the level of detail of a zoom (canvas_nodes.tsx lodOf).
func LodOf(k float32) Lod {
	switch {
	case k < 0.25:
		return LodFar
	case k < midBelow:
		return LodMid
	case k <= 1.5:
		return LodNormal
	}
	return LodNear
}

type viewT struct{ tx, ty, k float32 }

type tween struct {
	from, to [4]float32
	t0       time.Time
}

var easeGlide = ui.CubicBezier(.2, .8, .2, 1)

func (t *tween) at(now time.Time) ([4]float32, bool) {
	if t.t0.IsZero() {
		return t.to, false
	}
	p := float32(now.Sub(t.t0)) / float32(glide)
	if p >= 1 {
		t.t0 = time.Time{}
		return t.to, false
	}
	e := easeGlide(p)
	var out [4]float32
	for i := range out {
		out[i] = t.from[i] + (t.to[i]-t.from[i])*e
	}
	return out, true
}

type layoutSig struct {
	w        *client.Workspace
	prefs    int
	order    int
	vw, vh   float32
	keep     uint64
	dragID   string
	dragX    float32
	dragY    float32
	lang     string
	idleWfs  int
	selected string
}

type dragState struct {
	id      string
	dx, dy  float32
	moved   bool
	panning bool
}

type state struct {
	epoch            int64
	v                viewT
	W, H             float32
	placed, userView bool
	lastSeen         viewT
	hasSeen          bool
	opened           time.Time
	L                *Layout
	sig              layoutSig
	sortSig          string
	keepSig          uint64
	refitSig         string
	pendingFit       bool
	pendingFocus     string // "", "*", "g:<key>" or an agent id
	focusZoom        float32
	order            map[string]int
	orderVer         int
	reorderDue       time.Time
	lastInput        time.Time
	anchor           *anchorT
	cullRect         Rect
	cullLod          Lod
	cullOK           bool
	lod              Lod       // the level of detail shown last
	lodSet           bool      // lod was set
	lodAt            time.Time // when it changed (the content fades in)
	tw               map[string]*tween
	fade             map[string]time.Time
	anim             *viewAnim
	drag             dragState
	suppressClick    bool
	hoverID          string
	hoverSince       time.Time
	selected         string
	panelFor         string  // the card the side panel last kept in view (panel.go)
	panelAtW         float32 // at this canvas width
	outerW           float32 // the Graph's area, canvas and panel, last frame
	sheet            string
	renaming         string
	renameText       string
	pendingOpen      string
	openAt           time.Time
	searchVer        int
	menuOpen         string
	link             linkState // a line drawn from a card's handle (link.go)
	dlg              attachDlg // "Put X under Y?" or the "Move under…" picker
	ask              askDlg    // "Ask the advisor…" (advisor.go)
	headW            map[string]float32
	built            map[string]bool    // the cards built in the last frame (tests)
	heads            map[string]ui.Rect // the region heads' window rects, last frame (tests)
	rootB            ui.Rect            // the view's window rect
}

type anchorT struct {
	id     string
	sx, sy float32
}

type viewAnim struct {
	from, to viewT
	t0       time.Time
	d        time.Duration
}

// epoch tells this process's states from those brought back.
var epoch = time.Now().UnixNano()

func newState() state {
	return state{epoch: epoch, v: viewT{k: 1}, tw: map[string]*tween{}, fade: map[string]time.Time{}, headW: map[string]float32{}}
}

// grab hands tests the graph's state.
var grab func(*state)

var last *state // the graph shown last (Debug)

// DebugInfo is what the graph showed in its last frame, for tests of the
// pages around it.
type DebugInfo struct {
	Nodes []*Node            // the layout's cards
	Built map[string]bool    // those built (in view, or near it)
	Heads map[string]ui.Rect // the region heads' window rects
	Root  ui.Rect            // the graph's window rect
	K     float32            // the zoom
}

// Debug reports what the graph showed in its last frame (main thread).
func Debug() DebugInfo {
	if last == nil || last.L == nil {
		return DebugInfo{}
	}
	return DebugInfo{Nodes: last.L.Nodes, Built: last.built, Heads: last.heads, Root: last.rootB, K: last.v.k}
}

func (s *state) markUser(string) { s.userView = true }

func (s *state) top(phone bool) float32 {
	if phone {
		return 64
	}
	return 80
}

// View builds the graph of the workspace's agents; agents are those the
// board's filters keep (all the workspace's when none filter; the
// ancestors of those kept show as ghosts, for context). It returns its
// root, which grows in its parent.
func View(c *ui.Context, p *nui.Page, agents []client.Agent) ui.Element {
	// The canvas, and beside it the selected card's docked panel (panel.go).
	outer := ui.Row(c).Grow(1).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch)
	outer.Children(func() { canvas(c, p, agents, outer.LayoutBounds().W) })
	return outer
}

func canvas(c *ui.Context, p *nui.Page, agents []client.Agent, outerW float32) {
	k := nui.Tok(c)
	w := p.Workspace()
	root := ui.Box(c).Grow(1).MinHeight(0).MinWidth(0).Clip().Label(nui.T("Agent graph"))
	s := ui.Local(root, "graph", newState)
	if s.epoch != epoch {
		// A state this process didn't make (mygo dev brings a view's state
		// back across restarts): start afresh, as on opening.
		*s = newState()
	}
	if w == nil {
		root.Children(func() { nui.Loading(c) })
		return
	}
	if grab != nil {
		grab(s)
	}
	last = s
	now := c.Now()
	// Opening counts from the first frame the person can see with the
	// graph in place (a window opened in the background shows later):
	// until then and for a moment after, nothing glides.
	fresh := s.opened.IsZero() || now.Sub(s.opened) < freshFor
	if !s.opened.IsZero() && fresh {
		c.After(freshFor - now.Sub(s.opened))
	}
	motion := !c.Preferences().ReduceMotion
	if outerW > 0 {
		s.outerW = outerW
	}
	g := &gview{c: c, p: p, k: k, w: w, s: s, now: now, fresh: fresh, motion: motion, root: root,
		docked: !p.Phone && s.outerW >= dockMin}
	if !g.docked && s.selected != "" && s.sheet == "" && s.panelFor != "" {
		s.sheet = s.selected // the area narrowed under the panel: the sheet instead
	}

	// The viewport's size, from the last frame (none yet: measure first).
	b := root.LayoutBounds()
	if b.W > 0 && (b.W != s.W || b.H != s.H) {
		s.W, s.H = b.W, b.H
		s.cullOK = false
		// Until the person moves the view, it fits the work at any size
		// (the docked panel's coming or going changes no fit: autoFit).
		if s.placed && !s.userView && s.L != nil {
			s.anim = nil
			s.v = g.autoFit()
		}
	}
	if s.W == 0 || c.WindowHidden() {
		// No size yet, or a window out of sight (one opened in the
		// background builds once, then draws no frames): build again as
		// soon as frames run, rather than wait for the person's input.
		c.Invalidate()
		c.After(100 * time.Millisecond)
	}
	// A frame that changes the view's size (the window resized, the
	// approvals docking beside it) reads the size of the frame before:
	// once painted at its new size, build again, so that the layout, the
	// fit and the culling follow it rather than wait for the next input.
	app := p.App
	root.Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.W > 0 && (r.W != s.W || r.H != s.H) {
			go app.Update(func() {})
		}
	})
	g.layout(agents)
	g.input()
	g.timers()
	g.build()
	if s.opened.IsZero() && s.placed && !c.WindowHidden() {
		s.opened = now
		c.After(freshFor)
	}
	if g.docked {
		g.sidePanel()
	} else {
		s.panelFor = ""
	}
}

// gview is one frame's build of the graph.
type gview struct {
	c      *ui.Context
	p      *nui.Page
	k      *nui.Tokens
	w      *client.Workspace
	s      *state
	now    time.Time
	fresh  bool
	motion bool
	root   ui.Element

	approvals map[string]int
	hitSet    map[string]bool
	hits      []hitRef
	machines  machinesT
	lod       Lod
	kq        float32
	canFull   bool
	subCount  map[string]int
	lastMsg   map[string]client.TeamMessage
	linkOK    map[string]bool           // while a line is drawn: the agents it may end at
	hist      map[string][]client.Agent // each place's hand-off history (history.go)
	docked    bool                      // the selected card's panel docks beside the canvas (panel.go)
	tight     bool                      // a card's content built at a zoom below tightBelow (nodes.go layer)
	lodIn     float32                   // the cards' content fading in at a new level of detail, 0…1
}

func hashIDs(w *client.Workspace, agents []client.Agent) (map[string]bool, uint64) {
	if len(agents) == len(w.Agents) {
		return nil, 0
	}
	h := fnv.New64a()
	keep := make(map[string]bool, len(agents))
	for _, a := range agents {
		keep[a.ID] = true
		h.Write([]byte(a.ID))
		h.Write([]byte{0})
	}
	return keep, h.Sum64() | 1
}

func q100(v float32) float32 { return float32(math.Round(float64(v)/100) * 100) }

// layout lays the graph out again when what it shows changed.
func (g *gview) layout(agents []client.Agent) {
	s, w := g.s, g.w
	pr := CurrentPrefs()
	keep, keepSig := hashIDs(w, agents)
	for _, pa := range client.PlannedAgents(w) {
		if keep[pa.ParentID] { // a team the filters keep has its planned teammates
			keep[pa.ID] = true
		}
	}
	sortSig := fmt.Sprint(pr.Sort, pr.GroupBy, pr.TidyAt)
	if sortSig != s.sortSig {
		s.sortSig = sortSig
		s.order = nil
		s.orderVer++
	}
	refit := fmt.Sprint(keepSig, pr.GroupBy, pr.Dir)
	if s.refitSig != "" && refit != s.refitSig {
		s.pendingFocus = "*"
	}
	s.refitSig = refit
	offsets := pr.Pos[pr.GroupBy]
	if s.drag.id != "" && s.drag.moved && !s.drag.panning {
		o := cloneMap(offsets)
		cur := o[s.drag.id]
		o[s.drag.id] = Offset{cur.X + s.drag.dx, cur.Y + s.drag.dy}
		offsets = o
	}
	// The layout reads the whole area's width, the docked panel's too:
	// selecting a card folds no tree away (panel.go).
	lw := s.W
	if s.outerW > lw {
		lw = s.outerW
	}
	sig := layoutSig{w: w, prefs: prefsVersion(), order: s.orderVer, vw: q100(lw), vh: q100(s.H), keep: keepSig, lang: nui.Lang()}
	if s.drag.moved && !s.drag.panning {
		sig.dragID, sig.dragX, sig.dragY = s.drag.id, s.drag.dx, s.drag.dy
	}
	g.approvals = ApprovalsOf(w)
	if s.L != nil && sig == s.sig {
		return
	}
	s.sig = sig
	var prev map[string]bool
	if s.L != nil {
		prev = make(map[string]bool, len(s.L.Nodes))
		for _, n := range s.L.Nodes {
			prev[n.ID] = true
		}
	}
	inp := InputFrom(w, pr, keep, s.order, offsets, sig.vw, sig.vh)
	L := Compute(inp, prev)
	animate := !g.fresh && g.motion && !(s.drag.moved && !s.drag.panning) && s.L != nil && s.placed
	g.retarget(L, animate)
	s.L = L
	s.cullOK = false
	g.afterLayout()
}

// retarget points the cards', edges' and regions' glides at the new
// layout: from where they show now when animating, else at once.
func (g *gview) retarget(L *Layout, animate bool) {
	s, now := g.s, g.now
	seen := map[string]bool{}
	put := func(id string, to [4]float32, isNew bool) {
		seen[id] = true
		t := s.tw[id]
		if t == nil {
			s.tw[id] = &tween{from: to, to: to}
			if isNew && animate {
				s.fade[id] = now
			}
			return
		}
		cur, _ := t.at(now)
		if animate && cur != to {
			*t = tween{from: cur, to: to, t0: now}
		} else {
			*t = tween{from: to, to: to}
		}
	}
	for _, n := range L.Nodes {
		put(n.ID, [4]float32{n.X, n.Y, n.W, n.H}, n.IsNew)
	}
	for _, e := range L.Edges {
		put("E"+e.ID, [4]float32{e.X1, e.Y1, e.X2, e.Y2}, false)
	}
	for _, l := range L.Lines {
		put("E"+l.ID, [4]float32{l.X1, l.Y1, l.X2, l.Y2}, false)
	}
	for _, gr := range L.Groups {
		put("G"+gr.Key, [4]float32{gr.X, gr.Y, gr.W, gr.H}, false)
	}
	for id := range s.tw {
		if !seen[id] {
			delete(s.tw, id)
		}
	}
	for id, t0 := range s.fade {
		if !seen[id] || now.Sub(t0) > glide {
			delete(s.fade, id)
		}
	}
}

// pos is where a card, edge or region shows now (gliding to its place).
func (g *gview) pos(id string, to [4]float32) [4]float32 {
	if t := g.s.tw[id]; t != nil {
		if t.to != to {
			*t = tween{from: to, to: to}
		}
		p, moving := t.at(g.now)
		if moving {
			g.c.AnimationFrame()
		}
		return p
	}
	return to
}

// afterLayout: place the first view, follow the layout until the person
// moves the view, go where search asked, schedule a reorder.
func (g *gview) afterLayout() {
	s, L := g.s, g.s.L
	if s.W > 0 && !s.placed {
		s.placed = true
		s.v = g.autoFit()
		s.hasSeen = false
	} else if s.placed && !s.userView && s.anim == nil {
		s.v = g.autoFit()
	}
	if a := s.anchor; a != nil {
		s.anchor = nil
		if n := L.ByID[a.id]; n != nil {
			v := s.v
			g.animateTo(viewT{k: v.k, tx: v.tx + (a.sx - (v.tx + n.X*v.k)), ty: v.ty + (a.sy - (v.ty + n.Y*v.k))}, glide)
		}
	}
	if pf := s.pendingFocus; pf != "" && s.placed {
		s.pendingFocus = ""
		switch {
		case pf == "*":
			g.animateTo(g.autoFit(), 300*time.Millisecond)
		case len(pf) > 2 && pf[:2] == "g:":
			want := pf[2:]
			key := want
			if L.GroupByKey[want] == nil {
				for _, gr := range L.Groups {
					if baseKey(gr.Key) == want {
						key = gr.Key
						break
					}
				}
			}
			if n := L.ByID["sum:"+key]; n != nil {
				g.animateTo(g.centerOn(n.X, n.Y, n.W, n.H, max(s.v.k, 0.85)), 300*time.Millisecond)
			} else if gr := L.GroupByKey[key]; gr != nil {
				g.animateTo(g.fitView(Rect{gr.X, gr.Y, gr.W, gr.H}, 1, min(0.5, s.v.k)), 300*time.Millisecond)
			}
		default:
			if n := L.ByID[pf]; n != nil {
				z := s.focusZoom
				if z == 0 {
					z = max(s.v.k, 0.85)
				}
				g.animateTo(g.centerOn(n.X, n.Y, n.W, n.H, z), 300*time.Millisecond)
			}
		}
		s.focusZoom = 0
	}
	// The order the sort wants, against the one on screen.
	want := make(map[string]int, len(L.Desired))
	for i, k := range L.Desired {
		want[k] = i
	}
	if s.order == nil {
		s.order = want
		s.orderVer++
		return
	}
	prev := -1
	same := true
	for _, k := range L.Desired {
		if o, ok := s.order[k]; ok {
			if prev >= 0 && o < prev {
				same = false
				break
			}
			prev = o
		}
	}
	if same {
		s.reorderDue = time.Time{}
	} else if s.reorderDue.IsZero() {
		s.reorderDue = g.now.Add(reorderAfter)
	}
}

// timers: open a clicked card, apply a waiting reorder, run the view's
// animation, show the hover card.
func (g *gview) timers() {
	s, now := g.s, g.now
	if s.pendingOpen != "" {
		if !now.Before(s.openAt) {
			id := s.pendingOpen
			s.pendingOpen = ""
			g.act("open", id)
		} else {
			g.c.After(s.openAt.Sub(now))
		}
	}
	if !s.reorderDue.IsZero() {
		if now.Before(s.reorderDue) {
			g.c.After(s.reorderDue.Sub(now))
		} else if now.Sub(s.lastInput) < reorderAfter || s.drag.id != "" || s.renaming != "" || s.menuOpen != "" {
			s.reorderDue = now.Add(time.Second)
			g.c.After(time.Second)
		} else {
			s.reorderDue = time.Time{}
			id := s.selected
			if id == "" {
				id = g.nearestCenter()
			}
			if n := s.L.ByID[id]; n != nil {
				s.anchor = &anchorT{id: id, sx: s.v.tx + n.X*s.v.k, sy: s.v.ty + n.Y*s.v.k}
			}
			want := make(map[string]int, len(s.L.Desired))
			for i, k := range s.L.Desired {
				want[k] = i
			}
			s.order = want
			s.orderVer++
			g.c.AnimationFrame()
		}
	}
	if a := s.anim; a != nil {
		p := float32(1)
		if a.d > 0 {
			p = min(1, float32(now.Sub(a.t0))/float32(a.d))
		}
		e := 1 - float32(math.Pow(float64(1-p), 3))
		s.v = viewT{tx: a.from.tx + (a.to.tx-a.from.tx)*e, ty: a.from.ty + (a.to.ty-a.from.ty)*e, k: a.from.k + (a.to.k-a.from.k)*e}
		if p >= 1 {
			s.anim = nil
		} else {
			g.c.AnimationFrame()
		}
		g.apply()
	}
	// Search: reveal the asked-for match.
	if q, i, ver := searchNow(); ver != s.searchVer && s.placed && s.L != nil {
		s.searchVer = ver
		g.hits = hits(g.w, q)
		if len(g.hits) > 0 {
			g.reveal(g.hits[min(i, len(g.hits)-1)])
		}
	} else {
		g.hits = hits(g.w, q)
	}
	g.hitSet = map[string]bool{}
	for _, h := range g.hits {
		g.hitSet[h.id] = true
	}
}

func (g *gview) nearestCenter() string {
	v := g.visible()
	cx, cy := v.X+v.W/2, v.Y+v.H/2
	best, d := "", math.Inf(1)
	for _, n := range g.s.L.Nodes {
		if n.Agent == nil {
			continue
		}
		dd := math.Hypot(float64(n.X+n.W/2-cx), float64(n.Y+n.H/2-cy))
		if dd < d {
			best, d = n.ID, dd
		}
	}
	return best
}

func (g *gview) regionKey(a *client.Agent) string {
	switch CurrentPrefs().GroupBy {
	case ByDevice:
		if a.Device != "" {
			return "d:" + a.Device
		}
		return "d:" + g.w.Hub.Name
	case ByVendor:
		return "v:" + a.Program
	case ByStatus:
		return "s:" + rankNames[Rank(a, g.approvals)]
	}
	for _, t := range g.w.Tasks {
		if t.ID == a.TaskID {
			return "p:" + t.ProjectID
		}
	}
	return "p:"
}

// reveal opens a search hit's region, tree and its parent's sub-agents,
// and goes there.
func (g *gview) reveal(h hitRef) {
	s := g.s
	if h.group != "" {
		gk := h.group
		if gk[:2] == "p:" && CurrentPrefs().GroupBy != ByProject {
			return
		}
		fold := map[string]bool{"g:" + gk: true}
		if gk[:2] == "t:" {
			for i := range g.w.Agents {
				if g.w.Agents[i].TaskID == gk[2:] {
					fold["g:"+g.regionKey(&g.w.Agents[i])] = true
					break
				}
			}
		}
		SetPrefs(func(p *Prefs) {
			for k, v := range fold {
				p.Fold[k] = v
			}
		})
		s.pendingFocus = "g:" + gk
		return
	}
	var a *client.Agent
	for i := range g.w.Agents {
		if g.w.Agents[i].ID == h.id {
			a = &g.w.Agents[i]
		}
	}
	if a == nil {
		return
	}
	s.selected = a.ID
	if n := s.L.ByID[a.ID]; n != nil {
		g.animateTo(g.centerOn(n.X, n.Y, n.W, n.H, max(s.v.k, 0.85)), 300*time.Millisecond)
		return
	}
	s.pendingFocus = a.ID
	SetPrefs(func(p *Prefs) {
		p.Fold["g:"+g.regionKey(a)] = true
		p.Fold["g:t:"+a.TaskID] = true
		if a.Role == client.RoleSubagent && a.ParentID != "" {
			p.Fold["a:"+a.ParentID] = true
		}
	})
}

// ── The view ──

func (g *gview) visible() Rect {
	v := g.s.v
	return Rect{-v.tx / v.k, -v.ty / v.k, g.s.W / v.k, g.s.H / v.k}
}

func (g *gview) fitView(r Rect, maxZ, minZ float32) viewT {
	return g.fitIn(r, maxZ, minZ, g.s.W)
}

// fitIn fits r in a viewport W wide (the canvas's height), at a zoom of
// minZ…maxZ: centred where it fits, else from its top left corner.
func (g *gview) fitIn(r Rect, maxZ, minZ, W float32) viewT {
	s := g.s
	H, m, bottom, top := s.H, float32(40), float32(64), s.top(g.p.Phone)
	if g.p.Phone {
		// A phone fits the width, at a size that reads, from the top: the
		// rest is a swipe down away, as in a list.
		k := min(maxZ, max(phoneMinFit, (W-2*12)/max(r.W, 1)))
		return viewT{k: k, tx: max(12, (W-r.W*k)/2) - r.X*k, ty: top - r.Y*k}
	}
	k := max(minZ, clampK(min(min((W-2*m)/max(r.W, 1), (H-top-bottom)/max(r.H, 1)), maxZ)))
	return viewT{k: k, tx: max(m, (W-r.W*k)/2) - r.X*k, ty: top + max(0, (H-top-bottom-r.H*k)/2) - r.Y*k}
}

// autoFit is the view the page places by itself (on opening, as the
// window or the layout changes, until the person moves it): the whole
// board fitted, but not below fitFloor, where the cards still show what
// their agents are doing (a board larger than that shows from its top
// left, the rest a pan away). It fits the whole Graph area, the selected
// card's docked panel's too, so that selecting a card changes no zoom
// (the panel's keepVisible pans, when the card would be under it).
func (g *gview) autoFit() viewT {
	s := g.s
	return g.fitIn(s.L.Bounds, 1, fitFloor, max(s.W, s.outerW))
}

func (g *gview) centerOn(x, y, w, h, k float32) viewT {
	s := g.s
	return viewT{k: k, tx: s.W/2 - (x+w/2)*k, ty: (s.H+s.top(g.p.Phone))/2 - (y+h/2)*k}
}

func (g *gview) animateTo(to viewT, d time.Duration) {
	if !g.motion {
		d = 0
	}
	g.s.anim = &viewAnim{from: g.s.v, to: to, t0: g.now, d: d}
	g.c.AnimationFrame()
}

// apply keeps the work in sight: the view moves only while a card's
// centre stays inside the visible area below the toolbar. A move that
// would show none goes back to the last view that showed one (or, when
// none did, may only come closer to the work).
func (g *gview) apply() { g.s.applyGate(g.p.Phone) }

func (s *state) applyGate(phone bool) {
	L := s.L
	if L == nil || len(L.Nodes) == 0 || s.W == 0 || s.H == 0 {
		return
	}
	v := s.v
	t0, m := s.top(phone), float32(24)
	seen := false
	for _, n := range L.Nodes {
		cx, cy := v.tx+(n.X+n.W/2)*v.k, v.ty+(n.Y+n.H/2)*v.k
		if cx > m && cx < s.W-m && cy > t0+m && cy < s.H-m {
			seen = true
			break
		}
	}
	if seen {
		s.lastSeen, s.hasSeen = v, true
		return
	}
	if s.hasSeen {
		s.v = s.lastSeen
		if s.anim != nil {
			s.anim = nil
		}
	}
}

// zoomAt zooms to k keeping the point px, py (in the viewport) still.
func (s *state) zoomAt(px, py, k float32) {
	nk := clampK(k)
	v := &s.v
	v.tx = px - ((px-v.tx)/v.k)*nk
	v.ty = py - ((py-v.ty)/v.k)*nk
	v.k = nk
}

func (g *gview) zoomBy(f float32) {
	s := g.s
	s.markUser("view.go:732")
	v := s.v
	to := clampK(v.k * f)
	px, py := s.W/2, s.H/2
	g.animateTo(viewT{k: to, tx: px - ((px-v.tx)/v.k)*to, ty: py - ((py-v.ty)/v.k)*to}, 180*time.Millisecond)
}

// fitAll is the person's "Fit": everything in the canvas, at any zoom
// (below fitFloor if need be). The view is theirs after it: the page does
// not take it back to its own fit.
func (g *gview) fitAll() {
	g.s.markUser("fitAll")
	g.animateTo(g.fitView(g.s.L.Bounds, 1, minK), 300*time.Millisecond)
}

// input: the wheel, the touchpad's pinch, panning the background, keys.
func (g *gview) input() {
	s, root, phone := g.s, g.root, g.p.Phone
	root.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputZoom:
			s.lastInput, s.anim, s.hoverID = ev.Time, nil, ""
			s.markUser("view.go:749")
			s.zoomAt(ev.X, ev.Y, s.v.k*ev.Scale)
			s.applyGate(phone)
			return true
		case ui.InputScroll:
			s.lastInput, s.anim, s.hoverID = ev.Time, nil, ""
			s.markUser("view.go:754")
			if ev.Mods&(ui.Ctrl|ui.Super) != 0 {
				// Always by how far it scrolled: a browser may flag a
				// touchpad's small pinch steps as wheel notches, and a fixed
				// step per event made a light pinch jump to the limit. A
				// mouse notch (~100 px) still zooms by about a fifth.
				// The same rates as the timeline's: a touchpad's fine steps
				// (with Cmd, or Ctrl as a browser's pinch) at 0.01.
				rate := 0.0022
				if ev.Precise || math.Abs(float64(ev.DY)) < 50 {
					rate = 0.01
				}
				f := float32(math.Exp(-float64(ev.DY) * rate))
				if f != 0 {
					s.zoomAt(ev.X, ev.Y, s.v.k*f)
				}
			} else {
				s.v.tx -= ev.DX
				s.v.ty -= ev.DY
			}
			s.applyGate(phone)
			return true
		}
		return false
	})
	// A drag on the background pans.
	if dx, dy, ok := root.Dragged(); ok && (dx != 0 || dy != 0) {
		g.pan(dx, dy)
	}
	if root.DoubleClicked() {
		x, y, _ := root.PointerPosition()
		v := s.v
		to := clampK(v.k * 1.6)
		g.animateTo(viewT{k: to, tx: x - ((x-v.tx)/v.k)*to, ty: y - ((y-v.ty)/v.k)*to}, 220*time.Millisecond)
	} else if root.Clicked() {
		s.selected, s.sheet, s.pendingOpen = "", "", ""
	}
	if s.drag.id != "" || root.Pressed() {
		root.Cursor(ui.CursorGrabbing)
	} else {
		root.Cursor(ui.CursorGrab)
	}
	c := g.c
	c.OnShortcut(ui.Cmd, ui.KeyEqual, func() { g.zoomBy(1.25) })
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyEqual, func() { g.zoomBy(1.25) })
	c.OnShortcut(ui.Cmd, ui.KeyMinus, func() { g.zoomBy(0.8) })
	c.OnShortcut(ui.Cmd, ui.Key0, func() { g.fitAll() })
	c.OnShortcut(ui.Cmd, ui.Key1, func() { g.zoomBy(1 / s.v.k) })
	if s.link.from != "" {
		c.OnShortcut(0, ui.KeyEscape, func() { s.link = linkState{} })
	} else if s.selected != "" || s.sheet != "" {
		c.OnShortcut(0, ui.KeyEscape, func() {
			s.selected, s.sheet = "", ""
			SetSearch("", 0)
		})
	}
	if s.selected != "" && s.renaming == "" {
		id := s.selected
		c.OnShortcut(0, ui.KeyEnter, func() { g.act("open", id) })
	}
}

func (g *gview) pan(dx, dy float32) {
	s := g.s
	s.lastInput, s.anim, s.hoverID = g.now, nil, ""
	s.markUser("view.go:818")
	s.v.tx += dx
	s.v.ty += dy
	g.apply()
}

// cull picks what to build: the visible area and a margin, kept while the
// view stays inside it and the level of detail holds.
func (g *gview) cull() Culled {
	s := g.s
	v, lod := g.visible(), LodOf(s.v.k)
	inside := s.cullOK && v.X >= s.cullRect.X && v.Y >= s.cullRect.Y && v.X+v.W <= s.cullRect.X+s.cullRect.W && v.Y+v.H <= s.cullRect.Y+s.cullRect.H
	if !inside || s.cullLod != lod {
		mx, my := v.W*0.6, v.H*0.6
		s.cullRect = Rect{v.X - mx, v.Y - my, v.W + 2*mx, v.H + 2*my}
		s.cullLod, s.cullOK = lod, true
	}
	return s.L.Cull(s.cullRect)
}

// place sets a world element at a world rectangle, through the view.
func (g *gview) place(e ui.Element, x, y, w, h float32) ui.Element {
	v := g.s.v
	return e.Absolute().Left(0).Top(0).Size(w, h).TransformOrigin(0, 0).
		Transform(ui.Scaling(v.k, v.k).Then(ui.Translation(v.tx+x*v.k, v.ty+y*v.k)))
}

// fz is a type size that holds its on-screen size within [lo, hi] at any
// zoom (canvas.css "Type on the canvas"), in world units.
func (g *gview) fz(lo, size, hi float32) float32 {
	return max(lo/g.kq, min(size, hi/g.kq))
}

func (g *gview) build() {
	s, c, k := g.s, g.c, g.k
	L := s.L
	g.lod = LodOf(s.v.k)
	// A new level of detail fades its cards' content in, rather than swap
	// it in one frame (the cards' boxes stay as they are).
	if g.lod != s.lod {
		if s.lodSet && !g.fresh && g.motion {
			s.lodAt = g.now
		}
		s.lod, s.lodSet = g.lod, true
	}
	g.lodIn = 1
	if d := g.now.Sub(s.lodAt); d < lodFade {
		g.lodIn = 0.25 + 0.75*float32(d)/float32(lodFade)
		c.AnimationFrame()
	}
	g.kq = float32(math.Round(float64(s.v.k)/0.02) * 0.02)
	if g.kq <= 0 {
		g.kq = 0.02
	}
	g.machines = machinesOf(g.w)
	_, g.hist = Folded(g.w.Agents)
	g.canFull = g.w.Hub.Perm == "" || g.w.Hub.Perm == "full"
	g.subCount = map[string]int{}
	for _, a := range g.w.Agents {
		if a.Role == client.RoleSubagent && a.ParentID != "" {
			g.subCount[a.ParentID]++
		}
	}
	g.lastMsg = map[string]client.TeamMessage{}
	for _, m := range g.w.Messages {
		if x, ok := g.lastMsg[m.To]; !ok || x.Time.Before(m.Time) {
			g.lastMsg[m.To] = m
		}
	}
	for _, m := range g.w.Messages {
		g.lastMsg[m.From] = m // its own words win
	}
	if s.placed && s.anim == nil {
		g.apply()
	}
	g.linkOK = g.linkTargets()
	cu := g.cull()
	s.built = map[string]bool{}
	s.heads = map[string]ui.Rect{}
	s.rootB = g.root.Bounds()
	var dragIDs map[string]bool
	if s.drag.moved && !s.drag.panning {
		dragIDs = map[string]bool{}
		for _, id := range L.Subtree(s.drag.id) {
			dragIDs[id] = true
		}
	}
	g.root.Children(func() {
		if !s.placed {
			return
		}
		// Regions under everything.
		for _, gr := range cu.Groups {
			if gr.Level != "region" {
				continue
			}
			r := g.pos("G"+gr.Key, [4]float32{gr.X, gr.Y, gr.W, gr.H})
			g.place(ui.Box(c.Key("rg:"+gr.Key)), r[0], r[1], r[2], r[3]).Radius(nui.RSection+8).Border(1, k.Hairline).
				Background(k.Hover.Alpha(0.55)).IgnoreInput(true)
		}
		// Connectors.
		g.edges(cu)
		// Words on the lines: the near level only.
		if g.lod == LodNear {
			g.lineWords(cu)
		}
		// Cards; the dragged subtree on top.
		var lifted []*Node
		for _, n := range cu.Nodes {
			if dragIDs[n.ID] {
				lifted = append(lifted, n)
				continue
			}
			g.node(n, false)
		}
		for _, n := range lifted {
			g.node(n, true)
		}
		if s.link.from != "" {
			g.linkLine()
		}
		// Heads over the cards (a stuck region head floats over them).
		for _, gr := range cu.Groups {
			if gr.Level == "tree" && g.lod != LodFar {
				g.treeHead(gr)
			}
		}
		for _, gr := range cu.Groups {
			if gr.Level == "region" {
				g.regionHead(gr)
			}
		}
		if len(L.Nodes) == 0 {
			g.empty()
		}
		g.corner()
		g.hoverCard()
		if !g.docked {
			g.sheetView()
		}
		g.attachDialog()
		g.askDialog()
	})
}

// empty says there are no agents, and what to do.
func (g *gview) empty() {
	c, k := g.c, g.k
	filtered := g.s.sig.keep != 0
	ui.Column(c).Absolute().Fill().Center().Gap(12).TextColor(k.Text2).Children(func() {
		nui.Icon(c, "board", 28).TextColor(k.Text3)
		if filtered {
			ui.Text(c, nui.T("No agents match the filters.")).Bold().TextColor(k.Text2)
			if nui.Btn(c, nui.T("Clear filters"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
				g.boardQuery(map[string]string{"project": "", "status": "", "agent": "", "device": ""})
			}
		} else {
			ui.Text(c, nui.T("No agents yet.")).Bold().TextColor(k.Text2)
			if nui.Btn(c, nui.T("New task"), "plus", nui.BtnDefault, nui.BtnMd).Clicked() {
				g.p.Go("/new")
			}
		}
	})
}

// boardQuery changes some of the board's query parameters.
func (g *gview) boardQuery(patch map[string]string) {
	q := map[string]string{}
	for _, name := range []string{"view", "project", "status", "agent", "device"} {
		if v := g.p.Query(name); v != "" {
			q[name] = v
		}
	}
	for k, v := range patch {
		if v == "" {
			delete(q, k)
		} else {
			q[k] = v
		}
	}
	path := "/board"
	sep := "?"
	for _, name := range []string{"view", "project", "status", "agent", "device"} {
		if v := q[name]; v != "" {
			path += sep + name + "=" + v
			sep = "&"
		}
	}
	g.p.Go(path)
}

// ── Actions ──

func (g *gview) act(what, id string) {
	s, w, p := g.s, g.w, g.p
	s.menuOpen = ""
	var a *client.Agent
	for i := range w.Agents {
		if w.Agents[i].ID == id {
			a = &w.Agents[i]
		}
	}
	switch what {
	case "open":
		if a != nil {
			to := a.ID
			if a.Role == client.RoleSubagent && a.ParentID != "" {
				to = a.ParentID
			}
			p.Go("/session/" + to)
		}
	case "fork":
		var nid string
		p.App.Do(func(ctx context.Context, src client.Source) error {
			ops, ok := src.(client.TeamOps)
			if !ok {
				return errUnsupported
			}
			var err error
			nid, err = ops.Fork(ctx, id, client.ForkInput{})
			return err
		}, func() {
			if nid != "" {
				p.Go("/session/" + nid)
			}
		})
	case "terminal":
		if t, ok := p.App.Backend().(nui.Terminals); ok {
			go func() {
				if err := t.OpenTerminal(id); err != nil {
					p.App.Update(func() { p.App.Toast(nui.ErrText(err)) })
				}
			}()
		}
	case "stop", "resume":
		p.App.Do(func(ctx context.Context, src client.Source) error { return src.Control(ctx, id, what) }, nil)
	case "move-under":
		g.moveUnder(id)
	case "detach":
		g.detach(id)
	case "rename":
		if a != nil {
			s.renaming, s.renameText = id, a.Name
		}
	case "addagent":
		addagent.Open(w, id)
	case "addadvisor":
		if a != nil {
			g.addAdvisor(a)
		}
	case "only":
		if a != nil {
			for _, t := range w.Tasks {
				if t.ID == a.TaskID {
					g.boardQuery(map[string]string{"project": t.ProjectID})
				}
			}
		}
	case "pin":
		SetPrefs(func(pr *Prefs) {
			if contains(pr.PinTop, id) {
				var out []string
				for _, x := range pr.PinTop {
					if x != id {
						out = append(out, x)
					}
				}
				pr.PinTop = out
			} else {
				pr.PinTop = append([]string{id}, pr.PinTop...)
			}
		})
		s.order = nil
		s.orderVer++
	case "revoke":
		p.App.Do(func(ctx context.Context, src client.Source) error {
			ap, ok := src.(client.Approver)
			if !ok {
				return errUnsupported
			}
			return ap.SetMode(ctx, id, "ask", 0)
		}, nil)
	}
}

func (g *gview) rename(id, name string) {
	s := g.s
	s.renaming = ""
	var a *client.Agent
	for i := range g.w.Agents {
		if g.w.Agents[i].ID == id {
			a = &g.w.Agents[i]
		}
	}
	name = strings.TrimSpace(name)
	if a == nil || name == "" || name == a.Name {
		return
	}
	g.p.App.Do(func(ctx context.Context, src client.Source) error {
		r, ok := src.(client.Renamer)
		if !ok {
			return errUnsupported
		}
		return r.Rename(ctx, id, name)
	}, nil)
}

// tap is a click on a card: select it, which shows its side panel (a
// phone's sheet).
func (g *gview) tap(n *Node) {
	s := g.s
	s.lastInput = g.now
	s.pendingOpen = ""
	if n == nil || n.Agent == nil {
		s.selected, s.sheet = "", ""
		return
	}
	s.selected = n.Agent.ID
	if !g.docked && !n.Agent.Planned {
		s.sheet = n.Agent.ID
	}
}

// doubleTap is a double click on a card: it opens its conversation (a
// teammate not started has none: the view goes to it).
func (g *gview) doubleTap(n *Node) {
	s := g.s
	s.pendingOpen = ""
	if n.Agent != nil && !n.Agent.Planned {
		s.sheet = ""
		g.act("open", n.Agent.ID)
		return
	}
	k := s.v.k
	z := min(maxK, k*1.4)
	if k < 1.15 {
		z = 1.4
	}
	r := g.pos(n.ID, [4]float32{n.X, n.Y, n.W, n.H})
	s.markUser("view.go:1122")
	g.animateTo(g.centerOn(r[0], r[1], r[2], r[3], z), 300*time.Millisecond)
}
