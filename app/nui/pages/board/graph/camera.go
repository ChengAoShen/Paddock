package graph

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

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
	if s.compact {
		m, bottom = 8, 8
	}
	if g.p.Phone && !s.compact {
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
// When all of it would need less than fitFloor and the layout kept a
// team open in a project too big for the view (layout.go, Layout.Kept),
// that team is what it frames instead, at fitFloor or more (a phone fits
// the width as before). The person's "Fit" (fitAll) still shows it all.
func (g *gview) autoFit() viewT {
	s := g.s
	W := max(s.W, s.outerW)
	if s.compact {
		return g.compactFit(W)
	}
	if all := g.fitIn(s.L.Bounds, 1, minK, W); all.k >= fitFloor {
		return all
	}
	if s.L.Kept != "" && !g.p.Phone {
		return g.fitIn(s.L.Home, 1, fitFloor, W)
	}
	return g.fitIn(s.L.Bounds, 1, fitFloor, W)
}

// compactFit is the overview's copy's view: the whole board when it fits
// the box; else as wide as the box, from the top (the rest is under the
// widget's edge, the full board a click away), never below compactFloor,
// where the cards still name their agents (a whole workspace squeezed
// into a widget is dots).
func (g *gview) compactFit(W float32) viewT {
	s := g.s
	r := s.L.Bounds
	// The room over a region for its head: the compact copy draws none.
	for _, gr := range s.L.Groups {
		if gr.Level == "region" && gr.Y <= r.Y+.5 {
			r.Y, r.H = r.Y+compactHeadRoom, max(1, r.H-compactHeadRoom)
			break
		}
	}
	all := g.fitIn(r, 1, compactFloor, W)
	kw := min(1, max(compactFloor, (W-16)/max(r.W, 1)))
	if kw <= all.k {
		return all
	}
	return viewT{k: kw, tx: max(8, (W-r.W*kw)/2) - r.X*kw, ty: s.top(g.p.Phone) - r.Y*kw}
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
	if s.sees(v, phone) {
		s.lastSeen, s.hasSeen = v, true
		return
	}
	if s.anim != nil && s.sees(s.anim.to, phone) {
		return // on its way to a card (the selected one a re-layout moved): not lost
	}
	if s.hasSeen {
		s.v = s.lastSeen
		if s.anim != nil {
			s.anim = nil
		}
	}
}

// sees reports whether view v shows a card's centre below the toolbar.
func (s *state) sees(v viewT, phone bool) bool {
	t0, m := s.top(phone), float32(24)
	for _, n := range s.L.Nodes {
		cx, cy := v.tx+(n.X+n.W/2)*v.k, v.ty+(n.Y+n.H/2)*v.k
		if cx > m && cx < s.W-m && cy > t0+m && cy < s.H-m {
			return true
		}
	}
	return false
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
		case ui.InputPointerDown:
			if ev.Button == 1 && g.canNew() && g.emptyAt(ev.X, ev.Y) {
				// the "＋ New" menu, where it was clicked (newmenu.go)
				g.openNew(newWhere{kind: "bg", sx: ev.X, sy: ev.Y}, ev.X, ev.Y)
				return true
			}
			return false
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
		// the window's: a click on a card leaves the focus nowhere
		c.OnWindowShortcut(0, ui.KeyEscape, func() {
			s.selected, s.sheet, s.cardAt = "", "", ""
			SetSearch(g.p.App, "", 0)
		})
	}
	if s.selected != "" && s.renaming == "" && !c.FocusTakesText() {
		id := s.selected
		c.OnShortcut(0, ui.KeyEnter, func() { g.act("open", id) })
	}
	g.keys() // card.go: N, Space, Delete, ⌘Z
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
