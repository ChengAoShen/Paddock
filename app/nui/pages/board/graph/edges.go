package graph

// The graph's connectors (canvas_edges.tsx): soft curves under the cards,
// drawn in one layer of the world. Between machines they
// are dashed with a small network mark; a recent message runs along its
// line as two dots of light.

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

type edgeGeo struct {
	pts   [4]float32
	h     bool
	side  string // a message line's: up | right | none; "" for a tree edge
	kind  string
	flow  int
	net   bool
	quiet bool // an end does nothing now: a faint line
	time  time.Time
}

func edgePath(e edgeGeo) *ui.Path {
	x1, y1, x2, y2 := e.pts[0], e.pts[1], e.pts[2], e.pts[3]
	p := &ui.Path{}
	p.MoveTo(x1, y1)
	switch {
	case e.side == "up":
		h := min(84, 34+abs32(x2-x1)*0.12)
		p.CubeTo(x1, y1-h, x2, y2-h, x2, y2)
	case e.side == "right":
		h := min(56, 26+abs32(y2-y1)*0.12)
		p.CubeTo(x1+h, y1, x2+h, y2, x2, y2)
	case e.side == "none":
		p.LineTo(x2, y2)
	case e.h:
		dx := max(28, abs32(x2-x1)*0.5)
		p.CubeTo(x1+dx, y1, x2-dx, y2, x2, y2)
	default:
		dy := max(28, abs32(y2-y1)*0.5)
		p.CubeTo(x1, y1+dy, x2, y2-dy, x2, y2)
	}
	return p
}

// pointAt is the point at t (0..1) along an edge's curve.
func pointAt(e edgeGeo, t float32) (float32, float32) {
	x1, y1, x2, y2 := e.pts[0], e.pts[1], e.pts[2], e.pts[3]
	var c1x, c1y, c2x, c2y float32
	switch {
	case e.side == "up":
		h := min(84, 34+abs32(x2-x1)*0.12)
		c1x, c1y, c2x, c2y = x1, y1-h, x2, y2-h
	case e.side == "right":
		h := min(56, 26+abs32(y2-y1)*0.12)
		c1x, c1y, c2x, c2y = x1+h, y1, x2+h, y2
	case e.side == "none":
		return x1 + (x2-x1)*t, y1 + (y2-y1)*t
	case e.h:
		dx := max(28, abs32(x2-x1)*0.5)
		c1x, c1y, c2x, c2y = x1+dx, y1, x2-dx, y2
	default:
		dy := max(28, abs32(y2-y1)*0.5)
		c1x, c1y, c2x, c2y = x1, y1+dy, x2, y2-dy
	}
	u := 1 - t
	a, b, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
	return a*x1 + b*c1x + c*c2x + d*x2, a*y1 + b*c1y + c*c2y + d*y2
}

// lineMid is the top of a message line's arc.
func lineMid(e edgeGeo) point {
	x1, y1, x2, y2 := e.pts[0], e.pts[1], e.pts[2], e.pts[3]
	switch e.side {
	case "up":
		return point{(x1 + x2) / 2, min(y1, y2) - min(84, 34+abs32(x2-x1)*0.12)*0.75}
	case "right":
		return point{max(x1, x2) + min(56, 26+abs32(y2-y1)*0.12)*0.75, (y1 + y2) / 2}
	}
	return point{(x1 + x2) / 2, (y1 + y2) / 2}
}

const recentFlow = 20 * time.Minute

// layer is a box over all that is laid out, in the world's box, for a
// drawing in world units (paintWorld).
func (g *gview) layer() ui.Element {
	const around = 120 // a message's arc goes over the cards
	b := func() Rect { return g.s.lay.Get().Bounds }
	return atWorld(ui.Box(), func() (float32, float32) { return b().X - around, b().Y - around }).IgnoreInput(true).
		Style(style.Width(func() float32 { return b().W + 2*around }), style.Height(func() float32 { return b().H + 2*around }))
}

// paintWorld paints fn's world units in a layer's box r.
func (g *gview) paintWorld(p *ui.Painter, r ui.Rect, fn func()) {
	b := g.s.lay.Peek().Bounds
	p.Transform(ui.Translation(r.X-b.X+120, r.Y-b.Y+120), fn)
}

type point struct{ x, y float32 }

// drawn is what the connectors' layer draws.
type drawn struct {
	lines []edgeGeo
	marks []point // the network marks: one per place, none at the far level
}

func (g *gview) drawn() drawn {
	far, cu, f := g.lod.Get() == LodFar, g.cull.Get(), g.f()
	var d drawn
	for _, e := range cu.Edges {
		// quiet: the agent at the line's end does nothing now, so the line is
		// only who works under whom; the strong lines are where work goes on.
		n := g.s.lay.Get().ByID[e.To]
		quiet := n != nil && n.Agent != nil && IdleMember(*n.Agent) && f.approvals[e.To] == 0
		d.lines = append(d.lines, edgeGeo{pts: g.pos("E" + e.ID), h: e.H, kind: e.Kind, flow: e.Flow, net: e.Net, time: e.Time, quiet: quiet})
	}
	if far {
		return d
	}
	for _, l := range cu.Lines {
		d.lines = append(d.lines, edgeGeo{pts: g.pos("E" + l.ID), side: l.Side, kind: "msg", flow: 1, net: l.Net, time: l.Time})
	}
	for _, e := range d.lines {
		if !e.net {
			continue
		}
		at := point{(e.pts[0] + e.pts[2]) / 2, (e.pts[1] + e.pts[3]) / 2}
		if e.side != "" {
			at = lineMid(e)
		}
		if !slices.ContainsFunc(d.marks, func(m point) bool { return math.Hypot(float64(m.x-at.x), float64(m.y-at.y)) < 28 }) {
			d.marks = append(d.marks, at)
		}
	}
	return d
}

func (g *gview) edges() {
	k := g.k
	// what is drawn, and the zoom: strokes don't scale
	now := ui.NewMemoFunc(g.drawn, nil)
	zoom := ui.NewMemo(func() float32 { return g.s.view.Get().k })
	layer := g.layer().Draw(func(p *ui.Painter, r ui.Rect) {
		d, px, at := now.Peek(), 1/zoom.Peek(), p.Now()
		g.paintWorld(p, r, func() {
			for _, e := range d.lines {
				path := edgePath(e)
				col, w := k.AccentLine, 1.5*px
				switch e.kind {
				case "sub":
					col = k.Dash
				case "advise": // the advisor beside its lead: quiet, dashed
					col = k.Dash
					path.Dash(0, 3*px, 4*px)
				case "msg":
					col = k.Orange.Alpha(.55)
					path.Dash(0, 4*px, 5*px)
				}
				if e.flow != 0 && e.kind != "msg" {
					w = 2 * px
				}
				if e.quiet {
					w, col = 1*px, k.Dash.Alpha(.18)
				}
				if e.net {
					path.Dash(0, 6*px, 5*px)
				}
				p.StrokePath(path, w, col)
			}
			for _, m := range d.marks {
				netMark(p, k, m.x, m.y, px)
			}
			if LodOf(1/px) == LodFar {
				return
			}
			flows := func(e edgeGeo) bool { return e.flow != 0 && !e.time.IsZero() && time.Since(e.time) <= recentFlow }
			if !slices.ContainsFunc(d.lines, flows) || !g.moves(p, flowFPS) {
				return
			}
			for _, e := range d.lines {
				if !flows(e) {
					continue
				}
				col := k.Accent.Alpha(.85)
				switch e.kind {
				case "msg":
					col = k.Orange.Alpha(.85)
				case "sub":
					col = k.Text3.Alpha(.85)
				}
				base := float32(at.UnixMilli()%2800) / 2800
				for i := range 2 {
					t := base + float32(i)*0.5
					if t > 1 {
						t--
					}
					if e.flow < 0 {
						t = 1 - t
					}
					x, y := pointAt(e, t)
					p.FillPath((&ui.Path{}).Circle(x, y, 3), col)
				}
			}
		})
	})
	repaints(layer, func() { now.Get(); zoom.Get() })
}

// netMark is the small "over the network" mark on a line between machines.
func netMark(p *ui.Painter, k *nui.Tokens, x, y, px float32) {
	p.FillPath((&ui.Path{}).Circle(x, y, 9), k.SegOn)
	p.StrokePath((&ui.Path{}).Circle(x, y, 9), 1.5*px, k.AccentLine)
	g := k.AccentInk
	p.StrokePath((&ui.Path{}).Circle(x, y, 4.5), 1.2*px, g)
	m := &ui.Path{}
	m.MoveTo(x-4.5, y).LineTo(x+4.5, y)
	m.MoveTo(x, y-4.5).CubeTo(x-2, y-2, x-2, y+2, x, y+4.5)
	m.MoveTo(x, y-4.5).CubeTo(x+2, y-2, x+2, y+2, x, y+4.5)
	p.StrokePath(m, 1.2*px, g)
}

// wordVM is a line's words: the latest message on it, or a lead's count of
// subtasks (head alone).
type wordVM struct {
	key        string
	x, y, w    float32
	head, text string
}

// lineWords are the near level's words on the lines: the latest message
// (along its arc, or its edge) and "Dispatched N subtasks" by a lead. Each
// goes to the first point along its line where it covers no card and no
// other label, from the middle outwards (from the lead for the dispatch
// count); with no such point it doesn't show.
func (g *gview) lineWords() {
	k := g.k
	fs := g.fz(11, 11, 13)
	h := times(fs, 1.7)
	ui.For(ui.NewMemoFunc(func() []wordVM { return g.lineWordsAt(fs(), h()) }, slices.Equal), func(v wordVM) string { return v.key }, func(v wordVM) {
		atWorld(ui.Box(), func() (float32, float32) { return v.x - v.w/2, v.y - h()/2 }).Style(style.Width(v.w), style.Height(h)).Children(func() {
			nui.Glass(ui.Row().Style(fill, style.Padding(sides(fs, .9)), style.Radius(999), style.Align(style.Center), style.Justify(style.Center))).Children(func() {
				if v.text == "" {
					ui.Text(v.head).Style(style.FontSize(fs), style.TextColor(k.AccentInk), style.SingleLine(true))
					return
				}
				ui.RichText(func() {
					ui.Text(v.head).Style(style.FontWeight(600), style.TextColor(k.OrangeFG), style.FontSize(fs))
					ui.Text("："+v.text).Style(style.TextColor(k.Text2), style.FontSize(fs))
				}).Style(style.FontSize(fs), style.MaxLines(1)).Tooltip(v.text)
			})
		})
	})
}

func (g *gview) lineWordsAt(fs, h float32) []wordVM {
	cu, L, w := g.cull.Get(), g.s.lay.Get(), g.w()
	pad := 6 / g.kq.Get() // a few DIPs clear of cards
	var taken []Rect
	for _, n := range cu.Nodes {
		taken = append(taken, Rect{n.X - pad, n.Y - pad, n.W + 2*pad, n.H + 2*pad})
	}
	var out []wordVM
	// put places a label at the first free centre among pts.
	put := func(v wordVM, pts []point) {
		for _, p := range pts {
			r := Rect{p.x - v.w/2, p.y - h/2, v.w, h}
			if !slices.ContainsFunc(taken, func(t Rect) bool { return hit(r, t.X, t.Y, t.W, t.H) }) {
				taken = append(taken, Rect{r.X - pad, r.Y - pad, r.W + 2*pad, r.H + 2*pad})
				v.x, v.y = p.x, p.y
				out = append(out, v)
				return
			}
		}
	}
	along := func(e edgeGeo, ts ...float32) (out []point) {
		for _, t := range ts {
			x, y := pointAt(e, t)
			out = append(out, point{x, y})
		}
		return out
	}
	msg := func(key string, e edgeGeo, from, to, text string) {
		head := clipName(nameOf(w, from)) + " → " + clipName(nameOf(w, to))
		wide := min(fs*22, textWidth(g.p.App, head, fs, 600)+textWidth(g.p.App, "："+text, fs, 400)+fs*1.8+2)
		put(wordVM{key: key, w: wide, head: head, text: text}, along(e, .5, .42, .58, .34, .66, .26, .74, .18, .82, .1, .9))
	}
	for _, e := range cu.Edges {
		if e.Flow == 0 || e.Text == "" {
			continue
		}
		from, to := e.From, e.To
		if e.Flow < 0 {
			from, to = to, from
		}
		msg("ec:"+e.ID, edgeGeo{pts: [4]float32{e.X1, e.Y1, e.X2, e.Y2}, h: e.H}, from, to, e.Text)
	}
	for _, l := range cu.Lines {
		msg("lc:"+l.ID, edgeGeo{pts: [4]float32{l.X1, l.Y1, l.X2, l.Y2}, side: l.Side}, l.From, l.To, l.Text)
	}
	for _, l := range cu.Labels {
		text := nui.T("Dispatched {0} subtasks", l.N)
		v := wordVM{key: "lb:" + l.ID, w: textWidth(g.p.App, text, fs, 400) + fs*1.8 + 2, head: text}
		lead := l.ID[2:]
		// Along the lead's dispatch edges, from the lead; then above it.
		var pts []point
		for _, e := range cu.Edges {
			if e.From == lead && e.Kind == "dispatch" {
				pts = append(pts, along(edgeGeo{pts: [4]float32{e.X1, e.Y1, e.X2, e.Y2}, h: e.H}, .2, .35, .5)...)
			}
		}
		if n := L.ByID[lead]; n != nil {
			x := n.X + n.W - v.w/2
			pts = append(pts, point{x, n.Y - h/2 - pad*2}, point{x, n.Y + n.H + h/2 + pad*2})
		}
		put(v, pts)
	}
	return out
}
