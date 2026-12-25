package graph

import (
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// layoutSig is what the layout is made of: it is laid out again when one
// of these changed.
type layoutSig struct {
	w            *client.Workspace
	prefs, order int
	vw, vh       float32
	keep         uint64
	dragID       string
	dragX, dragY float32
	lang, peek   string
	filter       string
}

// frameSig is layoutSig and the room there is, which the view's fit follows.
type frameSig struct {
	layoutSig
	W, H, outerW float32
}

// keepOf are the agents the filters keep (nil: all), and their signature.
func keepOf(w *client.Workspace, agents []client.Agent) (map[string]bool, uint64) {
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

// frameSig is what the layout and the fit follow now.
func (g *gview) frameSig() frameSig {
	s, w := g.s, g.ws()
	size, outer := g.size.Get(), g.outerSize.Get()
	_, keep := keepOf(g.w(), g.agents())
	// The layout reads the whole area's width, the docked panel's too:
	// selecting a card folds no tree away (panel.go).
	sig := layoutSig{w: w, prefs: pageStateOf(g.p.App).prefs.Get().ver, order: s.orderVer.Get(), vw: q100(max(size.Width, outer.Width)), vh: q100(size.Height),
		keep: keep, lang: nui.Lang(), peek: s.peek.Get(), filter: fmt.Sprint(nui.BoardFiltersOf(g.p))}
	if d := s.drag.Get(); d.moved && !d.panning {
		sig.dragID, sig.dragX, sig.dragY = d.id, d.dx, d.dy
	}
	return frameSig{sig, size.Width, size.Height, outer.Width}
}

// follow lays out again and fits the view after what frameSig says changed.
func (g *gview) follow(f, _ frameSig) {
	s := g.s
	if f.w == nil || f.W == 0 || f.H == 0 {
		return
	}
	resized := max(f.W, f.outerW) != max(s.W, s.outerW) || f.H != s.H
	s.W, s.H, s.outerW = f.W, f.H, f.outerW
	if f.layoutSig != s.sig {
		s.sig = f.layoutSig
		g.layout()
	}
	// Until the person moves the view, it fits the work at any size (the
	// docked panel's coming or going changes no fit: autoFit).
	if resized && !s.userView {
		s.anim = nil
		s.view.Set(g.autoFit())
	}
	if s.anim == nil {
		g.apply()
	}
	g.recull(true)
}

// layout lays the graph out for s.sig.
func (g *gview) layout() {
	s, w := g.s, g.w()
	pr := CurrentPrefs(g.p.App)
	keep, _ := keepOf(w, g.agents())
	if keep != nil {
		for _, pa := range client.PlannedAgents(w) {
			if keep[pa.ParentID] { // a team the filters keep has its planned teammates
				keep[pa.ID] = true
			}
		}
		for _, a := range append(slices.Clone(w.EndedSubs), client.BackgroundAgents(w, time.Now())...) {
			if keep[a.ParentID] { // an agent kept has its background tasks and ended sub-agents
				keep[a.ID] = true
			}
		}
		for range 4 { // a draft under one kept (or a draft kept) is kept
			for _, d := range g.f().drafts {
				if keep[d.ParentID] {
					keep[d.ID] = true
				}
			}
		}
	}
	if s.newDraft != "" && g.findAgent(s.newDraft) != nil {
		s.newDraft = ""
	}
	if sig := fmt.Sprint(pr.Sort, pr.GroupBy, pr.TidyAt); sig != s.sortSig {
		if s.sortSig = sig; !s.keepPlace {
			s.order = nil
		}
	}
	// The places are decided anew when the person asks for another order,
	// grouping, look or filter, and when the room really changed; not for
	// what folds, opens, comes or goes.
	pack := fmt.Sprint(pr.Sort, pr.GroupBy, pr.TidyAt, pr.Dir, pr.Spacing, pr.Base, pr.ShowAsleep, s.sig.filter)
	if pr.Sort != SortManual { // in the person's own order a pin moves one (act)
		pack += fmt.Sprint(pr.PinTop)
	}
	room := max(s.W, s.outerW)
	if !s.keepPlace && (pack != s.packSig || abs32(room-s.packW) >= packStep || abs32(s.H-s.packH) >= packStep) {
		s.place = nil
	}
	s.packSig, s.keepPlace = pack, false
	packed := s.place == nil
	if packed {
		s.packW, s.packH = room, s.H
	}
	refit := fmt.Sprint(s.sig.filter, pr.ShowAsleep, pr.GroupBy, pr.Dir)
	if s.refitSig != "" && refit != s.refitSig {
		s.pendingFocus = "*"
	}
	s.refitSig = refit
	offsets, dragging := pr.Pos[pr.GroupBy], s.sig.dragID != ""
	if dragging {
		offsets = cloneMap(offsets)
		cur := offsets[s.sig.dragID]
		offsets[s.sig.dragID] = Offset{cur.X + s.sig.dragX, cur.Y + s.sig.dragY}
	}
	was := s.lay.Peek()
	var prev map[string]bool
	if len(was.Nodes) > 0 {
		prev = make(map[string]bool, len(was.Nodes))
		for _, n := range was.Nodes {
			prev[n.ID] = true
		}
	}
	inp := InputFrom(w, pr, keep, s.order, offsets, s.sig.vw, s.sig.vh)
	inp.Place = s.place
	if s.sig.peek != "" {
		inp.Peek = map[string]bool{s.sig.peek: true}
	}
	if s.order == nil {
		// laid out by its own snapshot from the start: the next refresh
		// moves nothing
		first := Compute(inp, nil)
		s.order = orderOf(first)
		inp.Order, inp.Place = s.order, first.Place
	}
	L := Compute(inp, prev)
	s.place = L.Place
	fit := packed && !s.sorted
	if !s.still { // else what was pressed stays under the pointer
		g.holdSelected(L)
	}
	s.still, s.sorted = false, false
	g.retarget(L, s.placed.Peek() && !dragging && g.freshLeft() == 0 && g.motion())
	s.lay.Set(L)
	g.afterLayout(L, fit, pr.Sort != SortManual)
	g.placeNew()
}

// holdSelected keeps the selected card where it is on screen when the
// layout L moves it (its draft got a folder and went to that project's
// region; a teammate joined above it): the view goes with the card, at
// its zoom. The page's own fit would show the whole board again and
// throw the card the person is editing somewhere else.
func (g *gview) holdSelected(L *Layout) {
	s := g.s
	id := s.selected.Peek()
	if id == "" || !s.placed.Peek() || s.anchor != nil || s.pendingFocus != "" || s.drag.Peek().id != "" {
		return
	}
	was, now := s.lay.Peek().ByID[id], L.ByID[id]
	if was == nil || now == nil || was.X == now.X && was.Y == now.Y {
		return
	}
	v := s.view.Peek()
	if s.anim != nil {
		v = s.anim.to // a second layout while the view glides after the first: where it is going
	}
	s.anchor = &anchorT{id: id, sx: v.tx + was.X*v.k, sy: v.ty + was.Y*v.k}
	s.userView = true
}

// retarget points the cards', edges' and regions' glides at the new
// layout: from where they show now when animating, else at once.
func (g *gview) retarget(L *Layout, animate bool) {
	s, now := g.s, g.now()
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
			delete(s.fade, id)
		}
	}
	if animate {
		g.loop.Start()
	}
}

// pos is where a card, edge or region shows now, gliding to its place:
// followed in a binding. It keeps the last place of one that went.
func (g *gview) pos(id string) [4]float32 {
	g.s.lay.Get()
	g.s.tick.Get()
	if t := g.s.tw[id]; t != nil {
		p, _ := t.at(g.now())
		return p
	}
	return [4]float32{}
}

// afterLayout: place the first view, fit one whose places were decided anew
// (fit) until the person moves the view, go where search asked, and, where
// a sort orders them (sorts), schedule a reorder.
func (g *gview) afterLayout(L *Layout, fit, sorts bool) {
	s := g.s
	switch {
	case !s.placed.Peek():
		s.view.Set(g.autoFit())
		s.hasSeen = false
		s.opened = g.now()
		s.placed.Set(true)
	case fit && !s.userView && s.anim == nil && L.ByID[s.selected.Peek()] == nil:
		// not under a selected card: the person is reading or editing it,
		// and a fit would change the zoom under them (holdSelected)
		s.view.Set(g.autoFit())
	}
	v := s.view.Peek()
	if h := s.hold; h != nil {
		s.hold = nil
		if n := L.ByID[h.id]; n != nil {
			v = viewT{k: v.k, tx: h.x - n.X*v.k, ty: h.y - (n.Y+n.H/2)*v.k}
			s.anim, s.userView = nil, true
			s.view.Set(v)
		}
	}
	if a := s.anchor; a != nil {
		s.anchor = nil
		if n := L.ByID[a.id]; n != nil {
			k := v.k
			if s.anim != nil {
				k = s.anim.to.k
			}
			g.animateTo(viewT{k: k, tx: a.sx - n.X*k, ty: a.sy - n.Y*k}, glide)
		}
	}
	if pf := s.pendingFocus; pf != "" {
		s.pendingFocus = ""
		switch {
		case pf == "*":
			g.animateTo(g.autoFit(), 300*time.Millisecond)
		case len(pf) > 2 && pf[:2] == "g:":
			key := pf[2:]
			if L.GroupByKey[key] == nil {
				for _, gr := range L.Groups {
					if baseKey(gr.Key) == pf[2:] {
						key = gr.Key
						break
					}
				}
			}
			if n := L.ByID["sum:"+key]; n != nil {
				g.animateTo(g.centerOn(n.X, n.Y, n.W, n.H, max(v.k, 0.85)), 300*time.Millisecond)
			} else if gr := L.GroupByKey[key]; gr != nil {
				g.animateTo(g.fitView(Rect{gr.X, gr.Y, gr.W, gr.H}, 1, min(0.5, v.k)), 300*time.Millisecond)
			}
		default:
			if n := L.ByID[pf]; n != nil {
				g.animateTo(g.centerOn(n.X, n.Y, n.W, n.H, max(v.k, 0.85)), 300*time.Millisecond)
			}
		}
	}
	// The order the sort wants, against the one on screen.
	if !sorts || sameOrder(s.order, orderOf(L)) {
		s.reorderDue = time.Time{}
	} else if s.reorderDue.IsZero() {
		g.reorderIn(reorderAfter)
	}
}

// orderOf is the order the sort wants, as a snapshot. A team split across
// regions is in Desired once for each: its first place counts, or the most
// urgent team would go last as the snapshot applies.
func orderOf(L *Layout) map[string]int {
	want := make(map[string]int, len(L.Desired))
	for i, k := range L.Desired {
		if _, ok := want[k]; !ok {
			want[k] = i
		}
	}
	return want
}

// groupsOf is what an order says of the regions and trees, not of the
// agents in a tree.
func groupsOf(order map[string]int) map[string]int {
	out := map[string]int{}
	for k, i := range order {
		if len(k) > 1 && k[1] == ':' {
			out[k] = i
		}
	}
	return out
}

// pointer is the pointer coming over the Graph or leaving it: no order
// changes under it.
func (g *gview) pointer(in bool) {
	s := g.s
	if s.pointerIn = in; !in && !s.reorderDue.IsZero() {
		g.reorderIn(reorderAfter)
	}
}

// sameOrder says whether what both orders have is in the same order.
func sameOrder(now, want map[string]int) bool {
	var keys []string
	for k := range want {
		if _, ok := now[k]; ok {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b string) int { return want[a] - want[b] })
	return slices.IsSortedFunc(keys, func(a, b string) int { return now[a] - now[b] })
}

// reorderIn asks for the waiting order in d.
func (g *gview) reorderIn(d time.Duration) {
	s := g.s
	if s.reorderStop != nil {
		s.reorderStop()
	}
	s.reorderDue = g.now().Add(d)
	s.reorderStop = g.c.After(d, g.reorder)
}

// reorder puts the cards in the order the sort wants, holding the selected
// card (or the one in the middle) where it is; later, while the person is
// at something.
func (g *gview) reorder() {
	s := g.s
	if s.reorderDue.IsZero() {
		return
	}
	if s.pointerIn {
		return // once it leaves (pointer)
	}
	if left := stillFor - g.now().Sub(s.arrangedAt); !s.arrangedAt.IsZero() && left > 0 {
		g.reorderIn(left)
		return
	}
	if g.held() {
		g.reorderIn(time.Second)
		return
	}
	s.reorderDue = time.Time{}
	id := s.selected.Peek()
	if id == "" {
		id = g.nearestCenter()
	}
	L, v := s.lay.Peek(), s.view.Peek()
	if n := L.ByID[id]; n != nil {
		s.anchor = &anchorT{id: id, sx: v.tx + n.X*v.k, sy: v.ty + n.Y*v.k}
	}
	want := orderOf(L)
	if !sameOrder(groupsOf(s.order), groupsOf(want)) {
		s.place, s.sorted = nil, true
	}
	s.order = want
	s.orderVer.Set(s.orderVer.Peek() + 1)
}

// held says whether the Graph keeps its order now: the person touched it a
// moment ago, something is open over it, a card is selected (its side card
// or its editor shows), or it was changed a moment ago (undo.go).
func (g *gview) held() bool {
	s, now := g.s, g.now()
	return now.Sub(s.lastInput) < reorderAfter || now.Sub(s.editAt) < editHold ||
		s.drag.Peek().id != "" || s.renaming.Peek() != "" || s.selected.Peek() != "" ||
		s.menus > 0 || s.dialogs > 0 || g.legend.Peek() || g.newMenuOpen()
}

// boardQuery changes some of the board's query parameters.
func (g *gview) boardQuery(patch map[string]string) { g.p.Go(nui.BoardQuery(g.p, patch)) }
