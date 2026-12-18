package graph

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"hash/fnv"
	"maps"
	"math"
	"paddock/app/client"
	"paddock/app/nui"
	"slices"
	"time"
)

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
	shown  func() bool // the window shows (nui.ViewShown): moving drawings ask for frames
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

// hashSet is a set's signature (0 for none), whatever its order.
func hashSet(set map[string]bool) uint64 {
	var sum uint64
	for id := range set {
		h := fnv.New64a()
		h.Write([]byte(id))
		sum += h.Sum64()
	}
	return sum
}

func q100(v float32) float32 { return float32(math.Round(float64(v)/100) * 100) }

// layout lays the graph out again when what it shows changed.
func (g *gview) layout(agents []client.Agent, stopped map[string]bool) {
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
	sig := layoutSig{w: w, prefs: prefsVersion(g.p.App), order: s.orderVer, vw: q100(lw), vh: q100(s.H), keep: keepSig, lang: nui.Lang(), peek: s.peek,
		stopped: hashSet(stopped)}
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
	inp.Stopped = stopped
	if len(stopped) > 0 {
		inp.Names = maps.Clone(inp.Names)
		if inp.Names == nil {
			inp.Names = map[string]string{}
		}
		inp.Names[StoppedRegion] = nui.T("Stopped")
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
