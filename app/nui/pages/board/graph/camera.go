package graph

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// ── The view ──

func (g *gview) visible() Rect { return visibleIn(g.s.view.Peek(), g.s.W, g.s.H) }

// visibleIn is the world a W × H canvas shows at v.
func visibleIn(v viewT, W, H float32) Rect {
	return Rect{-v.tx / v.k, -v.ty / v.k, W / v.k, H / v.k}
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
// When all of it would need less than fitFloor and the layout kept a
// team open in a project too big for the view (layout.go, Layout.Kept),
// that team is what it frames instead, at fitFloor or more (a phone fits
// the width as before). The person's "Fit" (fitAll) still shows it all.
func (g *gview) autoFit() viewT {
	s, L := g.s, g.s.lay.Peek()
	W := max(s.W, s.outerW)
	if all := g.fitIn(L.Bounds, 1, minK, W); all.k >= fitFloor {
		return all
	}
	if L.Kept != "" && !g.p.Phone {
		return g.fitIn(L.Home, 1, fitFloor, W)
	}
	return g.fitIn(L.Bounds, 1, fitFloor, W)
}

func (g *gview) centerOn(x, y, w, h, k float32) viewT {
	s := g.s
	return viewT{k: k, tx: s.W/2 - (x+w/2)*k, ty: (s.H+s.top(g.p.Phone))/2 - (y+h/2)*k}
}

// animateTo glides the view to to.
func (g *gview) animateTo(to viewT, d time.Duration) {
	s := g.s
	if !g.motion() {
		s.anim = nil
		s.view.Set(to)
		g.apply()
		g.recull(false)
		return
	}
	s.anim = &viewAnim{from: s.view.Peek(), to: to, t0: g.now(), d: d}
	g.loop.Start()
}

// step moves on what glides, each frame while something does: the view,
// the cards to their places, the new ones fading in.
func (g *gview) step(f ui.Frame) bool {
	s, now := g.s, f.Now
	if a := s.anim; a != nil {
		p := min(1, float32(now.Sub(a.t0))/float32(a.d))
		e := 1 - float32(math.Pow(float64(1-p), 3))
		s.view.Set(viewT{tx: a.from.tx + (a.to.tx-a.from.tx)*e, ty: a.from.ty + (a.to.ty-a.from.ty)*e, k: a.from.k + (a.to.k-a.from.k)*e})
		if p >= 1 {
			s.anim = nil
		}
		g.apply()
		g.recull(false)
	}
	moving := false
	for _, t := range s.tw {
		if t.t0.IsZero() {
			continue
		}
		moving = true
		if now.Sub(t.t0) >= glide {
			t.t0 = time.Time{}
		}
	}
	for id, t0 := range s.fade {
		moving = true
		if now.Sub(t0) >= glide {
			delete(s.fade, id)
		}
	}
	if moving {
		s.tick.Set(s.tick.Peek() + 1)
	}
	return moving || s.anim != nil
}

// apply keeps the work in sight: the view moves only while a card's
// centre stays inside the visible area below the toolbar. A move that
// would show none goes back to the last view that showed one (or, when
// none did, may only come closer to the work).
func (g *gview) apply() {
	s, v := g.s, g.s.view.Peek()
	if len(s.lay.Peek().Nodes) == 0 || s.W == 0 || s.H == 0 {
		return
	}
	if s.sees(v, g.p.Phone) {
		s.lastSeen, s.hasSeen = v, true
		return
	}
	if s.anim != nil && s.sees(s.anim.to, g.p.Phone) {
		return // on its way to a card (the selected one a re-layout moved): not lost
	}
	if s.hasSeen {
		s.view.Set(s.lastSeen)
		s.anim = nil
	}
}

// sees reports whether view v shows a card's centre below the toolbar.
func (s *state) sees(v viewT, phone bool) bool {
	t0, m := s.top(phone), float32(24)
	for _, n := range s.lay.Peek().Nodes {
		cx, cy := v.tx+(n.X+n.W/2)*v.k, v.ty+(n.Y+n.H/2)*v.k
		if cx > m && cx < s.W-m && cy > t0 && cy < s.H-m {
			return true
		}
	}
	return false
}

// recull picks what to make: the visible area and a margin, kept while the
// view stays inside it and is not much closer (force: whatever it was).
func (g *gview) recull(force bool) {
	s, v := g.s, g.visible()
	r := s.cullRect.Peek()
	inside := v.X >= r.X && v.Y >= r.Y && v.X+v.W <= r.X+r.W && v.Y+v.H <= r.Y+r.H
	if force || !inside || r.W > 6*v.W {
		mx, my := v.W*0.6, v.H*0.6
		s.cullRect.Set(Rect{v.X - mx, v.Y - my, v.W + 2*mx, v.H + 2*my})
	}
}

// touch is the person moving the view: it is theirs from now on, and what
// glides or hovers over it goes.
func (g *gview) touch() {
	g.s.anim, g.s.userView, g.s.lastInput = nil, true, g.now()
	g.unhover()
}

// moveTo is the view moved by hand to v.
func (g *gview) moveTo(v viewT) {
	g.touch()
	g.s.view.Set(v)
	g.apply()
	g.recull(false)
}

func (g *gview) pan(dx, dy float32) {
	v := g.s.view.Peek()
	g.moveTo(viewT{v.tx + dx, v.ty + dy, v.k})
}

// zoomed is the view zoomed to k keeping the point px, py (in the
// viewport) still.
func (v viewT) zoomed(px, py, k float32) viewT {
	k = clampK(k)
	return viewT{px - ((px-v.tx)/v.k)*k, py - ((py-v.ty)/v.k)*k, k}
}

func (g *gview) zoomBy(f float32) {
	v := g.s.view.Peek()
	g.s.userView = true
	g.animateTo(v.zoomed(g.s.W/2, g.s.H/2, v.k*f), 180*time.Millisecond)
}

// fitAll is the person's "Fit": everything in the canvas, at any zoom
// (below fitFloor if need be). The view is theirs after it: the page does
// not take it back to its own fit.
func (g *gview) fitAll() {
	g.s.userView = true
	g.animateTo(g.fitView(g.s.lay.Peek().Bounds, 1, minK), 300*time.Millisecond)
}

// input: the wheel, the touchpad's pinch, and panning the background.
func (g *gview) input() {
	s := g.s
	pressed := ui.NewSignal(false)
	g.root.OnHover(g.pointer).OnPinch(func(e ui.Pinch) {
		v := s.view.Peek()
		g.moveTo(v.zoomed(e.X, e.Y, v.k*e.Scale))
	}).OnScroll(func(e ui.ScrollEvent) bool {
		v := s.view.Peek()
		dx, dy := e.Distance()
		if e.Mods&(ui.Ctrl|ui.Super) != 0 {
			// Always by how far it scrolled: a browser may flag a
			// touchpad's small pinch steps as wheel notches, and a fixed
			// step per event made a light pinch jump to the limit. A
			// mouse notch (~100 px) still zooms by about a fifth.
			// The same rates as the timeline's: a touchpad's fine steps
			// (with Cmd, or Ctrl as a browser's pinch) at 0.01.
			rate := 0.0022
			if e.Precise || math.Abs(float64(dy)) < 50 {
				rate = 0.01
			}
			g.moveTo(v.zoomed(e.X, e.Y, v.k*float32(math.Exp(-float64(dy)*rate))))
			return true
		}
		g.moveTo(viewT{v.tx - dx, v.ty - dy, v.k})
		return true
	}).OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			s.noClick, s.at, s.clicks = e.Button != 0, e.Window, e.Clicks
			if e.Button == 1 && g.canNew() && g.emptyAt(e.X, e.Y) {
				// the "＋ New" menu, where it was clicked (newmenu.go)
				g.openNew(newWhere{kind: "bg", sx: e.X, sy: e.Y}, ui.Rect{X: e.Window.X, Y: e.Window.Y, W: 1, H: 1})
			}
			pressed.Set(e.Button == 0)
		case ui.PointerMove:
			if dx, dy := e.Window.X-s.at.X, e.Window.Y-s.at.Y; pressed.Peek() && (dx != 0 || dy != 0) {
				// a click may move a little: it pans from 4 on
				if !s.noClick && math.Hypot(float64(dx), float64(dy)) <= 4 {
					return
				}
				s.noClick, s.at = true, e.Window
				g.pan(dx, dy)
			}
		default:
			pressed.Set(false)
		}
	}).OnClick(func() {
		if s.noClick {
			return
		}
		if s.clicks == 2 {
			b := g.root.Bounds()
			v := s.view.Peek()
			s.userView = true
			g.animateTo(v.zoomed(s.at.X-b.X, s.at.Y-b.Y, v.k*1.6), 220*time.Millisecond)
			return
		}
		s.selected.Set("")
		s.sheet.Set("")
	}).Style(style.Cursor(func() style.CursorShape {
		if pressed.Get() || s.drag.Get().id != "" {
			return style.CursorGrabbing
		}
		return style.CursorGrab
	}))
}

// keys are the Graph's keys, none of them while a field takes text or a
// dialog shows (ui.Shortcut).
func (g *gview) keys() {
	s, a := g.s, g.p.App
	ui.Shortcut(ui.Cmd, ui.KeyEqual, func() { g.zoomBy(1.25) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyEqual, func() { g.zoomBy(1.25) })
	ui.Shortcut(ui.Cmd, ui.KeyMinus, func() { g.zoomBy(0.8) })
	ui.Shortcut(ui.Cmd, ui.Key0, g.fitAll)
	ui.Shortcut(ui.Cmd, ui.Key1, func() { g.zoomBy(1 / s.view.Peek().k) })
	ui.Show(func() bool { return s.link.Get().from != "" }, func() {
		ui.Shortcut(0, ui.KeyEscape, func() { s.link.Set(linkState{}) })
	}, func() {
		ui.Show(func() bool { return s.selected.Get() != "" || s.sheet.Get() != "" }, func() {
			ui.Shortcut(0, ui.KeyEscape, func() {
				s.selected.Set("")
				s.sheet.Set("")
				SetSearch(a, "", 0)
			})
		})
	})
	ui.Show(func() bool { return s.selected.Get() != "" && s.renaming.Get() == "" }, func() {
		ui.Shortcut(0, ui.KeyEnter, func() { g.act("open", s.selected.Peek()) })
	})
	if g.p.Phone {
		return
	}
	ui.Show(func() bool { return g.canNew() }, func() {
		ui.Shortcut(0, ui.KeyN, func() { g.openNewHere() })
	})
	ui.Shortcut(0, ui.KeySpace, func() {
		s.lastInput = g.now()
		if id := s.selected.Peek(); id != "" {
			s.lastSel = id
			s.selected.Set("")
			return
		}
		id := s.lastSel
		if id == "" || g.findAgent(id) == nil {
			id = g.nearestCenter()
		}
		s.selected.Set(id)
	})
	del := func() {
		if d := g.findAgent(s.selected.Peek()); d != nil && d.Draft && g.canDraft() {
			g.deleteDraft(d.ID)
		}
	}
	ui.Show(func() bool { return s.selected.Get() != "" }, func() {
		ui.Shortcut(0, ui.KeyDelete, del)
		ui.Shortcut(0, ui.KeyBackspace, del)
	})
	ui.Shortcut(ui.Cmd, ui.KeyZ, g.undoLast)
}

// atWorld places e at a world rectangle's corner, followed: in the world's
// box, whose pose is the view (view.go).
func atWorld(e ui.Element, at func() (x, y float32)) ui.Element {
	return e.Style(style.Position(style.Absolute), style.Left(0), style.Top(0), ui.LivePose(func() style.Transform {
		x, y := at()
		return style.Transform{X: x, Y: y}
	}))
}

// fz is a type size that holds its on-screen size within [lo, hi] at any
// zoom (canvas.css "Type on the canvas"), in world units, followed.
func (g *gview) fz(lo, size, hi float32) func() float32 {
	return func() float32 {
		kq := g.kq.Get()
		return max(lo/kq, min(size, hi/kq))
	}
}

// times is f times by, followed.
func times(f func() float32, by float32) func() float32 { return func() float32 { return f() * by } }

// scaled shows what draw makes size by size, in a square of side DIPs, as
// large as size says, followed: a mark on a card is not made again as the
// view zooms.
func scaled(size func() float32, side float32, draw func()) ui.Element {
	return ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(side), style.Height(side), ui.LivePose(func() style.Transform {
			return style.Transform{Scale: size() / side, OriginX: style.Frac(0), OriginY: style.Frac(0)}
		})).Children(draw)
	})
}

// icon is a card's icon, as large as size says, followed: the light drawing
// up to 13, as everywhere (nui.Icon).
func icon[V ui.StringValue](name V, size func() float32, col ...style.Color) ui.Element {
	return ui.Box().Style(style.NoShrink(true)).Children(func() {
		draw := func(side float32) func() {
			return func() {
				scaled(size, side, func() {
					e := nui.Icon(name, side)
					for _, c := range col {
						e.Style(style.TextColor(c))
					}
				})
			}
		}
		ui.Show(func() bool { return size() <= 13 }, draw(12), draw(16))
	})
}

// mark is a state's mark, as large as size says, followed.
func mark(m func() nui.StateKind, size func() float32) {
	scaled(size, 10, func() { ui.DynamicOn(m, func(m nui.StateKind) { nui.StateMark(m, 10) }) })
}
