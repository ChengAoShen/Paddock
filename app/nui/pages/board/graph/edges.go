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
	time       time.Time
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
		geo = append(geo, edgeGeo{pts: g.pos("E"+e.ID, [4]float32{e.X1, e.Y1, e.X2, e.Y2}), h: e.H, kind: e.Kind, flow: e.Flow, net: e.Net, cross: e.Cross, time: e.Time})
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
				case "msg":
					col = k.Orange.Alpha(.55)
					path.Dash(0, 4*px, 5*px)
				}
				if e.flow != 0 && e.kind != "msg" {
					w = 2 * px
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
			if anim {
				p.AnimationFrameRate(30)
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
// (on its arc, or along its edge) and "Dispatched N subtasks".
func (g *gview) lineWords(cu Culled) {
	c, k := g.c, g.k
	fs := g.fz(11, 11, 13)
	chip := func(key string, x, y float32, center bool, build func()) {
		e := g.place(ui.Box(c.Key(key)), x, y, fs*22, 1)
		e.Children(func() {
			in := nui.Glass(c, ui.Row(c).Absolute().Left(0).Top(0).Padding(fs*.35, fs*.9).Radius(999).MaxWidth(fs*22).Shrink(0))
			if center {
				in.TranslatePercent(-50, -50)
			}
			in.Children(build)
		})
	}
	msg := func(key string, x, y float32, from, to, text string) {
		chip(key, x, y, true, func() {
			ui.RichText(c,
				ui.Span{Text: clipName(nameOf(g.w, from)) + " → " + clipName(nameOf(g.w, to)), Weight: 600, Color: k.OrangeFG, Size: fs},
				ui.Span{Text: "：" + text, Color: k.Text2, Size: fs}).FontSize(fs).MaxLines(1).Tooltip(text)
		})
	}
	for _, l := range cu.Lines {
		pts := g.pos("E"+l.ID, [4]float32{l.X1, l.Y1, l.X2, l.Y2})
		x, y := lineMid(l, pts)
		msg("lc:"+l.ID, x, y, l.From, l.To, l.Text)
	}
	for _, e := range cu.Edges {
		if e.Flow == 0 || e.Text == "" {
			continue
		}
		pts := g.pos("E"+e.ID, [4]float32{e.X1, e.Y1, e.X2, e.Y2})
		from, to := e.From, e.To
		if e.Flow < 0 {
			from, to = to, from
		}
		msg("ec:"+e.ID, (pts[0]+pts[2])/2, (pts[1]+pts[3])/2, from, to, e.Text)
	}
	for _, l := range cu.Labels {
		chip("lb:"+l.ID, l.X, l.Y, false, func() {
			ui.Text(c, nui.T("Dispatched {0} subtasks", l.N)).FontSize(fs).TextColor(k.AccentInk).SingleLine()
		})
	}
}
