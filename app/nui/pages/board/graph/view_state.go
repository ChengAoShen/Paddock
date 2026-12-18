package graph

import (
	"errors"
	"github.com/egoist/mygo/ui"
	"math"
	"paddock/app/client"
	"paddock/app/nui"
	"time"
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
	// sizeTriesMax is how many builds in a row wait for the graph's size
	// (view.go): 5 s of 100 ms.
	sizeTriesMax = 50
)

// How many times a second the moving drawings step: a running card's
// slow glow (6.4 s), a waiting card's ring (1.6 s) and the dots moving
// along a line. They need no more; the display's rate is 60–120.
const (
	glowFPS = 10
	ringFPS = 15
	flowFPS = 20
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
	stopped  uint64 // the agents in the Stopped region (hashSet)
}

type dragState struct {
	id      string
	dx, dy  float32
	moved   bool
	panning bool
}

type state struct {
	// sizeTries counts the builds in a row that found the graph with no
	// size yet (view.go): each asks for another a moment later, up to
	// sizeTriesMax.
	sizeTries        int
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
	host             bool // NewMenuHost's: the "＋ New" menu alone, no Graph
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
