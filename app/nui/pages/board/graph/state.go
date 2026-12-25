package graph

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

const (
	minK, maxK = 0.1, 2.5
	// phoneMinFit is the smallest size a phone's first view shows the
	// graph at: below it the cards' names no longer read.
	phoneMinFit  = 0.7
	minimapAt    = 12
	reorderAfter = 3500 * time.Millisecond
	freshFor     = 1200 * time.Millisecond
	// stillFor is how long after a fold or a move no order changes by
	// itself; packStep how much the room changes before the places are
	// decided anew.
	stillFor   = time.Minute
	packStep   = 100
	glide      = 450 * time.Millisecond
	hoverDelay = 550 * time.Millisecond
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

// viewT is the view: a world point x shows at tx+x*k.
type viewT struct{ tx, ty, k float32 }

// tween is a card's, edge's or region's way to its new place.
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
		return t.to, false
	}
	e := easeGlide(p)
	var out [4]float32
	for i := range out {
		out[i] = t.from[i] + (t.to[i]-t.from[i])*e
	}
	return out, true
}

// dragState is a press on a card: it moves the card and its subtree, or
// (panning) the view.
type dragState struct {
	id      string
	dx, dy  float32 // world units
	moved   bool
	panning bool
}

// anchorT holds a card where it is on screen over a new layout.
type anchorT struct {
	id     string
	sx, sy float32
}

// holdT is where a card goes on screen as soon as it is laid out: its left
// edge and its middle, in the canvas.
type holdT struct {
	id   string
	x, y float32
}

// viewAnim is the view on its way.
type viewAnim struct {
	from, to viewT
	t0       time.Time
	d        time.Duration
}

// state is the view's own, made with it. What shows is in signals; the
// rest is read by handlers and the layout alone.
type state struct {
	view     *ui.Signal[viewT]
	lay      *ui.Signal[*Layout] // never nil
	cullRect *ui.Signal[Rect]
	placed   *ui.Signal[bool]
	tick     *ui.Signal[int] // moves on with each frame of a glide
	orderVer *ui.Signal[int]
	drag     *ui.Signal[dragState]
	move     *ui.Signal[moveT]     // a region or tree moved among the others (arrange.go)
	link     *ui.Signal[linkState] // a line drawn from a card's handle (link.go)
	over     *ui.Signal[string]    // the card under the pointer
	hover    *ui.Signal[string]    // the card whose hover card shows
	selected *ui.Signal[string]
	sheet    *ui.Signal[string] // the card in the phone's sheet
	renaming *ui.Signal[string]
	peek     *ui.Signal[string] // a sub-agent shown for a search hit or focus, its fold untouched
	line     *ui.Signal[string] // the side card's "Send it a line"

	W, H         float32 // the canvas
	outerW       float32 // the canvas and the docked panel
	userView     bool    // the person moved the view: the page no longer fits it
	lastSeen     viewT
	hasSeen      bool
	opened       time.Time
	sig          layoutSig
	sortSig      string
	refitSig     string
	pendingFocus string // "", "*", "g:<key>" or an agent id
	order        map[string]int
	reorderDue   time.Time
	reorderStop  func()
	lastInput    time.Time
	editAt       time.Time // the last change of the structure: nothing reorders for editHold after it
	anchor       *anchorT
	place        *Place    // where the regions and trees are (place.go); nil: decided by the next layout
	packSig      string    // what it was decided for (layout)
	packW, packH float32   // and the room there was
	keepPlace    bool      // the next layout takes place as it is (keepPlace)
	still        bool      // the next layout leaves the view alone: a fold, a move
	sorted       bool      // the next layout is a new order's (reorder)
	hold         *holdT    // a folded region's strip goes where its head was
	arrangedAt   time.Time // the last fold or move: no order changes by itself for stillFor
	pointerIn    bool      // the pointer is over the Graph
	tw           map[string]*tween
	fade         map[string]time.Time
	anim         *viewAnim
	at           ui.Point // the pointer, last (a drag's or a pan's)
	clicks       int      // of the press going on
	noClick      bool     // the press was a drag: its click does nothing
	hoverStop    func()
	tipped       int     // the parts of a card with tooltips of their own under the pointer (gview.tip)
	panelFor     string  // the card the side panel last kept in view (panel.go)
	panelAtW     float32 // at this canvas width
	lastSel      string  // the card selected last (Space shows its side card again)
	newDraft     string  // a draft just made and selected, until the workspace has it
	placeAt      *placeT // where a new draft goes once laid out
	form         *nui.Form[client.Draft]
	formOf       string          // the draft the form edits
	launching    map[string]bool // the drafts whose launch is under way
	leaving      map[string]bool // the drafts launched or deleted: their form saves no more
	menus        int             // the cards' menus open
	dialogs      int             // the graph's dialogs open
	undo         []undoOp        // the structure's changes' inverses, for ⌘Z (undo.go)

	rows  map[string]ui.Element // the cards made
	heads map[string]ui.Element // the region heads
	pop   ui.Element            // the floating card
}

func newState() *state {
	return &state{
		view: ui.NewSignal(viewT{k: 1}), lay: ui.NewSignal(&Layout{Bounds: Rect{W: 1, H: 1}}), cullRect: ui.NewSignal(Rect{}),
		placed: ui.NewSignal(false), tick: ui.NewSignal(0), orderVer: ui.NewSignal(0),
		drag: ui.NewSignal(dragState{}), move: ui.NewSignal(moveT{}), link: ui.NewSignal(linkState{}), over: ui.NewSignal(""), hover: ui.NewSignal(""),
		selected: ui.NewSignal(""), sheet: ui.NewSignal(""), renaming: ui.NewSignal(""), peek: ui.NewSignal(""), line: ui.NewSignal(""),
		tw: map[string]*tween{}, fade: map[string]time.Time{}, launching: map[string]bool{}, leaving: map[string]bool{},
		rows: map[string]ui.Element{}, heads: map[string]ui.Element{},
	}
}

func (s *state) top(phone bool) float32 {
	if phone {
		return 64
	}
	return 80
}

// DebugInfo is what the graph shows, for tests of the pages around it.
type DebugInfo struct {
	Nodes []*Node            // the layout's cards
	Built map[string]bool    // those made (in view, or near it)
	Heads map[string]ui.Rect // the region heads' window rects
	Root  ui.Rect            // the graph's window rect
	K     float32            // the zoom
	Home  Rect               // what the first view frames when all would be too small (Layout.Home)
	TX    float32            // the view's offset: a card at X shows at Root.X+TX+X*K
	TY    float32
	Pop   ui.Rect // the floating card's window rect (popCard), or none
}

// Debug reports what the graph shows (main thread).
func Debug(a *nui.App) DebugInfo {
	g := pageStateOf(a).last
	if g == nil {
		return DebugInfo{}
	}
	s, L, v := g.s, g.s.lay.Peek(), g.s.view.Peek()
	d := DebugInfo{Nodes: L.Nodes, Built: map[string]bool{}, Heads: map[string]ui.Rect{}, Root: g.root.Bounds(), K: v.k, Home: L.Home, TX: v.tx, TY: v.ty}
	for id := range s.rows {
		d.Built[id] = true
	}
	for key, el := range s.heads {
		if r := el.Bounds(); r.W > 0 {
			d.Heads[key] = r
		}
	}
	if s.pop.Valid() {
		d.Pop = s.pop.Bounds()
	}
	return d
}

// nearestCenter is the agent's card nearest the middle of the view.
func (g *gview) nearestCenter() string {
	v := g.visible()
	cx, cy := v.X+v.W/2, v.Y+v.H/2
	best, d := "", math.Inf(1)
	for _, n := range g.s.lay.Peek().Nodes {
		if n.Agent == nil {
			continue
		}
		if dd := math.Hypot(float64(n.X+n.W/2-cx), float64(n.Y+n.H/2-cy)); dd < d {
			best, d = n.ID, dd
		}
	}
	return best
}
