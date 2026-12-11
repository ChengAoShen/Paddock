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
// Tidy, QuickFold, and SetSearch for the search field.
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
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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
	selected string
	peek     string
}

type dragState struct {
	id      string
	dx, dy  float32
	moved   bool
	panning bool
}

type state struct {
	owner            *graphState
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
	pendingFocus     string // "", "*", "g:<key>" or an agent id
	peek             string // a sub-agent shown for a search hit or focus, its fold untouched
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
	popH             float32 // the floating card's height, last frame (panel.go)
	popB             ui.Rect // its window rect, last frame (tests)
	hoverH           float32 // the hover card's height, last frame (overlays.go)
	renaming         string
	renameText       string
	pendingOpen      string
	openAt           time.Time
	searchVer        int
	menuOpen         string
	link             linkState        // a line drawn from a card's handle (link.go)
	dlg              attachDlg        // "Put X under Y?" or the "Move under…" picker
	ask              askDlg           // "Ask the advisor…" (advisor.go)
	role             roleAsk          // "Make X a lead?" before a running agent's role changes (drafts.go)
	ed               draftEd          // the draft being edited (drafts.go)
	placeAt          *placeT          // where a new draft goes once laid out
	menuLive         bool             // a card's menu or the "＋ New" menu was built in the last frame
	menuSeen         bool             // ... in the frame before (the reorder waits: timers)
	nm               newMenu          // the "＋ New" menu (newmenu.go)
	ts               tplSave          // the "Save as template" dialog (templates.go)
	fp               nui.FolderPicker // the folder picker the menu and the drafts share
	undo             []undoOp         // the structure's changes' inverses, for ⌘Z (undo.go)
	editAt           time.Time        // the last change of the structure: nothing reorders for editHold after it
	cardAt           string           // the side card's item asked for by a card's bubble: "approve", "blocked", "conflict" (card.go)
	lastSel          string           // the card selected last (Space shows its side card again)
	line             string           // the side card's "Send it a line"
	legend           bool             // the legend's popover is open (legend.go)
	sleep            sleepAsk         // "Put X to sleep?" before Delete puts an agent to sleep (card.go)
	newDraft         string           // a draft just made and selected, until the workspace has it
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

// the graph shown last (Debug)

// DebugInfo is what the graph showed in its last frame, for tests of the
// pages around it.
type DebugInfo struct {
	Nodes []*Node            // the layout's cards
	Built map[string]bool    // those built (in view, or near it)
	Heads map[string]ui.Rect // the region heads' window rects
	Root  ui.Rect            // the graph's window rect
	K     float32            // the zoom
	Home  Rect               // what the first view frames when all would be too small (Layout.Home)
	TX    float32            // the view's offset: a card at X shows at Root.X+TX+X*K
	TY    float32
	Pop   ui.Rect // the floating card's window rect (popCard), or none
}

// Debug reports what the graph showed in its last frame (main thread).
func Debug(a *nui.App) DebugInfo {
	if pageStateOf(a).last == nil || pageStateOf(a).last.L == nil {
		return DebugInfo{}
	}
	return DebugInfo{Nodes: pageStateOf(a).last.L.Nodes, Built: pageStateOf(a).last.built, Heads: pageStateOf(a).last.heads, Root: pageStateOf(a).last.rootB, K: pageStateOf(a).last.v.k, Home: pageStateOf(a).last.L.Home,
		TX: pageStateOf(a).last.v.tx, TY: pageStateOf(a).last.v.ty, Pop: pageStateOf(a).last.popB}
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
	page := pageStateOf(p.App)
	if s.epoch != epoch || (s.owner != nil && s.owner != page) {
		// A state this process didn't make (mygo dev brings a view's state
		// back across restarts): start afresh, as on opening.
		*s = newState()
	}
	s.owner = page
	if w == nil {
		root.Children(func() { nui.Loading(c) })
		return
	}
	if pageStateOf(p.App).grab != nil {
		pageStateOf(p.App).grab(s)
	}
	pageStateOf(p.App).last = s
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
	g.canFull = w.Hub.Perm == "" || w.Hub.Perm == "full" // input's keys read it before build
	if p.Phone && s.selected != "" && s.sheet == "" && s.panelFor != "" {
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
	drafts    []client.Agent            // the drafts as cards (client.DraftAgents)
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
	pr := CurrentPrefs(g.p.App)
	keep, keepSig := hashIDs(w, agents)
	for _, pa := range client.PlannedAgents(w) {
		if keep[pa.ParentID] { // a team the filters keep has its planned teammates
			keep[pa.ID] = true
		}
	}
	g.drafts = client.DraftAgents(w)
	if s.newDraft != "" && g.findAgent(s.newDraft) != nil {
		s.newDraft = ""
	}
	if keep != nil {
		for _, a := range append(slices.Clone(w.EndedSubs), client.BackgroundAgents(w, g.now)...) {
			if keep[a.ParentID] { // an agent kept has its background tasks and ended sub-agents
				keep[a.ID] = true
			}
		}
		for range 4 { // a draft under one kept (or a draft kept) is kept
			for _, d := range g.drafts {
				if keep[d.ParentID] {
					keep[d.ID] = true
				}
			}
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
	if s.peek != "" && s.peek != s.selected {
		s.peek = ""
	}
	sig := layoutSig{w: w, prefs: prefsVersion(g.p.App), order: s.orderVer, vw: q100(lw), vh: q100(s.H), keep: keepSig, lang: nui.Lang(), peek: s.peek}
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
	if s.peek != "" {
		inp.Peek = map[string]bool{s.peek: true}
	}
	L := Compute(inp, prev)
	animate := !g.fresh && g.motion && !(s.drag.moved && !s.drag.panning) && s.L != nil && s.placed
	g.holdSelected(L)
	g.retarget(L, animate)
	s.L = L
	s.cullOK = false
	g.afterLayout()
	g.placeNew()
}

// holdSelected keeps the selected card where it is on screen when the
// layout L moves it (its draft got a folder and went to that project's
// region; a teammate joined above it): the view goes with the card, at
// its zoom. The page's own fit would show the whole board again and
// throw the card the person is editing somewhere else.
func (g *gview) holdSelected(L *Layout) {
	s := g.s
	if s.selected == "" || s.L == nil || !s.placed || s.anchor != nil || s.pendingFocus != "" || s.drag.id != "" {
		return
	}
	was, now := s.L.ByID[s.selected], L.ByID[s.selected]
	if was == nil || now == nil || was.X == now.X && was.Y == now.Y {
		return
	}
	v := s.v
	if s.anim != nil {
		v = s.anim.to // a second layout while the view glides after the first: where it is going
	}
	s.anchor = &anchorT{id: s.selected, sx: v.tx + was.X*v.k, sy: v.ty + was.Y*v.k}
	s.markUser("holdSelected")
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
	} else if s.placed && !s.userView && s.anim == nil && L.ByID[s.selected] == nil {
		// not under a selected card: the person is reading or editing it,
		// and a fit would change the zoom under them (holdSelected)
		s.v = g.autoFit()
	}
	if a := s.anchor; a != nil {
		s.anchor = nil
		if n := L.ByID[a.id]; n != nil {
			k := s.v.k
			if s.anim != nil {
				k = s.anim.to.k
			}
			g.animateTo(viewT{k: k, tx: a.sx - n.X*k, ty: a.sy - n.Y*k}, glide)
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
		} else if now.Sub(s.lastInput) < reorderAfter || s.drag.id != "" || s.renaming != "" || s.menuOpen != "" ||
			s.menuSeen || s.role.open || g.editingDraft() || g.held(now) {
			// nothing moves under a menu, a question, a side card or a
			// draft's editor, nor for a moment after an edit (undo.go)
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
	if q, i, ver := searchNow(g.p.App); ver != s.searchVer && s.placed && s.L != nil {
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
	g.leaveDraft()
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
	switch CurrentPrefs(g.p.App).GroupBy {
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
		if gk[:2] == "p:" && CurrentPrefs(g.p.App).GroupBy != ByProject {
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
		SetPrefs(g.p.App, func(p *Prefs) {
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
	// A sub-agent folded into its parent's chip is shown for now; the
	// parent's fold is the person's and stays as it is.
	if a.Role == client.RoleSubagent && a.ParentID != "" {
		s.peek = a.ID
	}
	// the region key reads the prefs: worked out before SetPrefs holds them
	rk := g.regionKey(a)
	SetPrefs(g.p.App, func(p *Prefs) {
		p.Fold["g:"+rk] = true
		p.Fold["g:t:"+a.TaskID] = true
	})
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
	s.menuSeen, s.menuLive = s.menuLive, false
	cu := g.cull()
	s.built = map[string]bool{}
	s.heads = map[string]ui.Rect{}
	s.rootB = g.root.Bounds()
	s.popB = ui.Rect{}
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
		g.newMenuView()
		s.fp.Dialog(c, g.p, g.w)
		g.hoverCard()
		switch {
		case g.p.Phone:
			g.sheetView()
		case !g.docked:
			g.popCard()
		}
		g.attachDialog()
		g.askDialog()
		g.roleDialog()
		g.sleepDialog()
		g.saveTemplateView()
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
