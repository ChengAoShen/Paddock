package graph

// The graph's connectors (canvas_edges.tsx): soft curves under the cards,
// drawn in one layer through the view's transform. Between machines they
// are dashed with a small network mark; a recent message runs along its
// line as two dots of light.

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

type edgeGeo struct {
	pts        [4]float32
	h          bool
	side       string // a message line's: up | right | none; "" for a tree edge
	kind       string
	flow       int
	net, cross bool
	quiet      bool // an end does nothing now: a faint line
	time       time.Time
}

// quietEdge: the agent at the line's end does nothing now, so the line is
// only who works under whom; the strong lines are where work goes on.
func (g *gview) quietEdge(e *Edge) bool {
	n := g.s.L.ByID[e.To]
	return n != nil && n.Agent != nil && IdleMember(*n.Agent) && g.approvals[e.To] == 0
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

// lineMid is where a message line's words go: the top of its arc.
func lineMid(l *Line, pts [4]float32) (float32, float32) {
	x1, y1, x2, y2 := pts[0], pts[1], pts[2], pts[3]
	switch l.Side {
	case "up":
		h := min(84, 34+abs32(x2-x1)*0.12)
		return (x1 + x2) / 2, min(y1, y2) - h*0.75
	case "right":
		h := min(56, 26+abs32(y2-y1)*0.12)
		return max(x1, x2) + h*0.75, (y1 + y2) / 2
	}
	return (x1 + x2) / 2, (y1 + y2) / 2
}

const recentFlow = 20 * time.Minute

func (g *gview) edges(cu Culled) {
	c, k, s := g.c, g.k, g.s
	far := g.lod == LodFar
	geo := make([]edgeGeo, 0, len(cu.Edges)+len(cu.Lines))
	for _, e := range cu.Edges {
		geo = append(geo, edgeGeo{pts: g.pos("E"+e.ID, [4]float32{e.X1, e.Y1, e.X2, e.Y2}), h: e.H, kind: e.Kind, flow: e.Flow, net: e.Net, cross: e.Cross, time: e.Time, quiet: g.quietEdge(e)})
	}
	if !far {
		for _, l := range cu.Lines {
			geo = append(geo, edgeGeo{pts: g.pos("E"+l.ID, [4]float32{l.X1, l.Y1, l.X2, l.Y2}), side: l.Side, kind: "msg", flow: 1, net: l.Net, time: l.Time})
		}
	}
	// One network mark per place, none at the far level.
	type mark struct{ x, y float32 }
	var marks []mark
	if !far {
		add := func(x, y float32) {
			for _, m := range marks {
				if math.Hypot(float64(m.x-x), float64(m.y-y)) < 28 {
					return
				}
			}
			marks = append(marks, mark{x, y})
		}
		for _, e := range geo {
			if !e.net {
				continue
			}
			if e.side != "" {
				var l Line
				l.Side = e.side
				x, y := lineMid(&l, e.pts)
				add(x, y)
			} else {
				add((e.pts[0]+e.pts[2])/2, (e.pts[1]+e.pts[3])/2)
			}
		}
	}
	flowing := g.motion && !far && !g.fresh
	v := s.v
	ui.Box(c).Absolute().Fill().IgnoreInput(true).Draw(func(p *ui.Painter, r ui.Rect) {
		now := p.Now()
		p.Transform(ui.Scaling(v.k, v.k).Then(ui.Translation(r.X+v.tx, r.Y+v.ty)), 0, 0, func() {
			px := 1 / v.k // one screen DIP in world units: strokes don't scale
			anim := false
			for _, e := range geo {
				path := edgePath(e)
				col, w := accentLine(k), 1.5*px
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
					w, col = 1*px, k.Dash.Alpha(float32(k.Dash.A)/255*.7)
				}
				if e.net {
					path.Dash(0, 6*px, 5*px)
				}
				p.StrokePath(path, w, col)
			}
			for _, m := range marks {
				netMark(p, k, m.x, m.y, px)
			}
			if flowing {
				for _, e := range geo {
					if e.flow == 0 || e.time.IsZero() || now.Sub(e.time) > recentFlow {
						continue
					}
					anim = true
					col := k.Accent.Alpha(.85)
					switch e.kind {
					case "msg":
						col = k.Orange.Alpha(.85)
					case "sub":
						col = k.Text3.Alpha(.85)
					}
					base := float32(now.UnixMilli()%2800) / 2800
					for i := 0; i < 2; i++ {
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
			}
			if anim && g.shown() {
				p.AnimationFrameRate(flowFPS)
			}
		})
	})
}

// netMark is the small "over the network" mark on a line between machines.
func netMark(p *ui.Painter, k *nui.Tokens, x, y, px float32) {
	p.FillPath((&ui.Path{}).Circle(x, y, 9), k.SegOn)
	p.StrokePath((&ui.Path{}).Circle(x, y, 9), 1.5*px, accentLine(k))
	g := k.AccentInk
	p.StrokePath((&ui.Path{}).Circle(x, y, 4.5), 1.2*px, g)
	m := &ui.Path{}
	m.MoveTo(x-4.5, y).LineTo(x+4.5, y)
	m.MoveTo(x, y-4.5).CubeTo(x-2, y-2, x-2, y+2, x, y+4.5)
	m.MoveTo(x, y-4.5).CubeTo(x+2, y-2, x+2, y+2, x, y+4.5)
	p.StrokePath(m, 1.2*px, g)
}

// lineWords are the near level's words on the lines: the latest message
// (along its arc, or its edge) and "Dispatched N subtasks" by a lead. Each
// goes to the first point along its line where it covers no card and no
// other label, from the middle outwards (from the lead for the dispatch
// count); with no such point it doesn't show.
func (g *gview) lineWords(cu Culled) {
	c, k := g.c, g.k
	fs := g.fz(11, 11, 13)
	h := fs * 1.7
	pad := 6 / g.kq // a few DIPs clear of cards
	var taken []Rect
	for _, n := range cu.Nodes {
		r := g.pos(n.ID, [4]float32{n.X, n.Y, n.W, n.H})
		taken = append(taken, Rect{r[0] - pad, r[1] - pad, r[2] + 2*pad, r[3] + 2*pad})
	}
	free := func(r Rect) bool {
		for _, t := range taken {
			if r.X < t.X+t.W && t.X < r.X+r.W && r.Y < t.Y+t.H && t.Y < r.Y+r.H {
				return false
			}
		}
		return true
	}
	// spot finds a free centre for a w-wide label among points of a line.
	spot := func(w float32, pts [][2]float32) (float32, float32, bool) {
		for _, p := range pts {
			r := Rect{p[0] - w/2, p[1] - h/2, w, h}
			if free(r) {
				taken = append(taken, Rect{r.X - pad, r.Y - pad, r.W + 2*pad, r.H + 2*pad})
				return p[0], p[1], true
			}
		}
		return 0, 0, false
	}
	along := func(e edgeGeo, ts []float32) [][2]float32 {
		out := make([][2]float32, len(ts))
		for i, t := range ts {
			x, y := pointAt(e, t)
			out[i] = [2]float32{x, y}
		}
		return out
	}
	middleOut := []float32{.5, .42, .58, .34, .66, .26, .74, .18, .82, .1, .9}
	chip := func(key string, x, y, w float32, build func()) {
		g.place(ui.Box(c.Key(key)), x-w/2, y-h/2, w, h).Children(func() {
			nui.Glass(c, ui.Row(c).Fill().Padding(0, fs*.9).Radius(999).AlignItems(ui.Center).Justify(ui.Center)).Children(build)
		})
	}
	msg := func(key string, e edgeGeo, from, to, text string) {
		head := clipName(nameOf(g.w, from)) + " → " + clipName(nameOf(g.w, to))
		w := min(fs*22, textWidth(g.p.App, head, fs, 600)+textWidth(g.p.App, "："+text, fs, 400)+fs*1.8+2)
		x, y, ok := spot(w, along(e, middleOut))
		if !ok {
			return
		}
		chip(key, x, y, w, func() {
			ui.RichText(c,
				ui.Span{Text: head, Weight: 600, Color: k.OrangeFG, Size: fs},
				ui.Span{Text: "：" + text, Color: k.Text2, Size: fs}).FontSize(fs).MaxLines(1).Tooltip(text)
		})
	}
	for _, e := range cu.Edges {
		if e.Flow == 0 || e.Text == "" {
			continue
		}
		from, to := e.From, e.To
		if e.Flow < 0 {
			from, to = to, from
		}
		geo := edgeGeo{pts: g.pos("E"+e.ID, [4]float32{e.X1, e.Y1, e.X2, e.Y2}), h: e.H}
		msg("ec:"+e.ID, geo, from, to, e.Text)
	}
	for _, l := range cu.Lines {
		geo := edgeGeo{pts: g.pos("E"+l.ID, [4]float32{l.X1, l.Y1, l.X2, l.Y2}), side: l.Side}
		msg("lc:"+l.ID, geo, l.From, l.To, l.Text)
	}
	for _, l := range cu.Labels {
		text := nui.T("Dispatched {0} subtasks", l.N)
		w := textWidth(g.p.App, text, fs, 400) + fs*1.8 + 2
		lead := l.ID[2:]
		// Along the lead's dispatch edges, from the lead; then above it.
		var pts [][2]float32
		for _, e := range cu.Edges {
			if e.From == lead && e.Kind == "dispatch" {
				pts = append(pts, along(edgeGeo{pts: g.pos("E"+e.ID, [4]float32{e.X1, e.Y1, e.X2, e.Y2}), h: e.H}, []float32{.2, .35, .5})...)
			}
		}
		if n := g.s.L.ByID[lead]; n != nil {
			r := g.pos(n.ID, [4]float32{n.X, n.Y, n.W, n.H})
			pts = append(pts, [2]float32{r[0] + r[2] - w/2, r[1] - h/2 - pad*2}, [2]float32{r[0] + r[2] - w/2, r[1] + r[3] + h/2 + pad*2})
		}
		x, y, ok := spot(w, pts)
		if !ok {
			continue
		}
		chip("lb:"+l.ID, x, y, w, func() {
			ui.Text(c, text).FontSize(fs).TextColor(k.AccentInk).SingleLine()
		})
	}
}
