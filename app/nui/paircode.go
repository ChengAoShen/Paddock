package nui

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

// The pairing code, drawn round: a standard QR code (level L, which a
// real link with a relay already fills to 93 modules a side) of round
// dots and rounded finder rings, on a white disc whose rim is a halftone
// of lighter dots with a tint flowing round it. The rim's dots are not
// part of the code and stay outside its quiet zone; the code's dots never
// move, a slow sheen only passes over them. Any phone camera reads it as
// it reads a square one.

// PairLook is what the code shows.
type PairLook int

const (
	PairLive    PairLook = iota // the code, to scan
	PairWaiting                 // a code is being made: the rim alone
	PairExpired                 // the code's time ran out: dimmed
	PairDone                    // a device paired: the code fades, a check
)

// pairQuiet is the quiet zone in modules: the rim's dots stay outside it.
const pairQuiet = 4

// pairCodeOf is the last link encoded, kept: the view builds often.
var pairCodeOf struct {
	url string
	n   int
	on  []bool
}

// pairModules is the module grid of url's QR code, n a side.
func pairModules(url string) (n int, on []bool) {
	if url == "" {
		return 0, nil
	}
	if pairCodeOf.url == url {
		return pairCodeOf.n, pairCodeOf.on
	}
	code, err := qr.Encode(url, qr.L)
	if err != nil {
		return 0, nil
	}
	n = code.Size
	on = make([]bool, n*n)
	for y := range n {
		for x := range n {
			on[y*n+x] = code.Black(x, y)
		}
	}
	pairCodeOf.url, pairCodeOf.n, pairCodeOf.on = url, n, on
	return n, on
}

// PairCode draws url's code as a disc size points across; since is when
// the look began (the paired check draws itself from then).
//
// Two layers, so that a frame of motion costs a few fills: under, what
// moves (a white disc, a slowly turning tint, the code's ink with its
// sheen); over it, kept as a bitmap (Cache), the disc's white face with a
// hole for each dot. Through the code's holes shows the ink, through the
// rim's the tint. It moves only while the window shows and the system
// does not ask for less motion.
func PairCode(c *ui.Context, url string, look PairLook, since time.Time, size float32) ui.Element {
	k := Tok(c)
	motion := !c.Preferences().ReduceMotion && !c.WindowHidden()
	n, on := pairModules(url)
	box := ui.Box(c).Size(size, size).Shrink(0)
	if look == PairLive && n > 0 {
		box.Label(T("Pairing code"))
	}
	box.Children(func() {
		ui.Box(c).Absolute().Fill().PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
			drawPairUnder(p, pairGeometry(p, r, n), look, since, motion)
		})
		ui.Box(c).Absolute().Fill().PassThrough().Cache().Draw(func(p *ui.Painter, r ui.Rect) {
			drawPairFace(p, k, pairGeometry(p, r, n), on, look)
		})
		if look == PairDone {
			ui.Box(c).Absolute().Fill().PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
				drawPairCheck(p, k, pairGeometry(p, r, n), since, motion)
			})
		}
	})
	return box
}

// pairInk is the code's dots: near black with a little blue, dark on the
// white disc in either theme.
var pairInk = ui.RGB(22, 26, 38)

// pairTints are the rim's colors round the disc: blue, violet, pink,
// amber and back.
var pairTints = []ui.Color{ui.RGB(10, 132, 255), ui.RGB(120, 90, 235), ui.RGB(255, 70, 120), ui.RGB(255, 160, 40), ui.RGB(10, 132, 255)}

// pairGeom places the code in its disc.
type pairGeom struct {
	cx, cy, R float32 // the disc
	n, grid   int     // the code's modules a side; the rim's grid (n, or a real code's while waiting)
	m         float32 // a module
	x0, y0    float32 // the code's top left
	half      float32 // the quiet zone's outer edge, from the centre
}

// pairGeometry fits the code and its quiet zone in the square the disc
// holds, a module in from its edge, on whole pixels: a module of 4.2
// pixels drifts against the screen's, and dots blurred across two are
// what decoders misread.
func pairGeometry(p *ui.Painter, r ui.Rect, n int) pairGeom {
	g := pairGeom{cx: r.X + r.W/2, cy: r.Y + r.H/2, R: min(r.W, r.H) / 2, n: n, grid: n}
	if n == 0 {
		g.grid = 93
	}
	cells := float32(g.grid + 2*pairQuiet)
	px := p.Scale()
	g.m = float32(math.Floor(float64(2*g.R/(float32(math.Sqrt2)*cells+2)*px))) / px
	snap := func(v float32) float32 { return float32(math.Round(float64(v*px))) / px }
	g.x0, g.y0 = snap(g.cx-float32(g.grid)*g.m/2), snap(g.cy-float32(g.grid)*g.m/2)
	g.half = cells * g.m / 2
	return g
}

// pairFade is how much of the code's ink shows: all, but going once
// paired.
func pairFade(look PairLook, since, now time.Time, motion bool) float32 {
	switch {
	case look != PairDone:
		return 1
	case !motion:
		return 0
	}
	return clamp01(1 - float32(now.Sub(since).Seconds())/.6)
}

// drawPairUnder is what shows through the face's holes, moving: the
// tint, three bright arcs turning round the disc, and the code's ink with
// a lighter, bluer sheen crossing it every 6s (still dark enough to read
// as black).
func drawPairUnder(p *ui.Painter, g pairGeom, look PairLook, since time.Time, motion bool) {
	now := p.Now()
	sec := float64(now.UnixMilli()%600000) / 1000
	if !motion {
		sec = 0
	}
	disc := ui.Rect{X: g.cx - g.R, Y: g.cy - g.R, W: 2 * g.R, H: 2 * g.R}
	fade := pairFade(look, since, now, motion)
	p.ClipPath((&ui.Path{}).Circle(g.cx, g.cy, g.R), func() {
		p.Fill(disc, ui.RGB(255, 255, 255), 0)
		strength := float32(.7)
		if look == PairExpired {
			strength = .35
		}
		tint := ui.ConicGradient{Angle: float32(math.Mod(sec*9, 360))}
		for i := 0; i <= 24; i++ {
			at := float32(i) / 24
			j := min(int(at*4), 3)
			c := pairTints[j].MixOklab(pairTints[j+1], at*4-float32(j))
			wave := float32(.5 + .5*math.Cos(float64(at)*2*math.Pi*3-sec*2*math.Pi/13))
			if !motion || look == PairExpired {
				wave = .6
			}
			tint.Stops = append(tint.Stops, ui.GradientStop{Color: c.Alpha(strength * (.35 + .65*wave)), At: at})
		}
		p.FillConicGradient(disc, tint, 0)
		if g.n == 0 || fade == 0 {
			return
		}
		code := ui.Rect{X: g.x0, Y: g.y0, W: float32(g.n) * g.m, H: float32(g.n) * g.m}
		al := fade
		if look == PairExpired {
			al = .2
		}
		ink := pairInk.Alpha(al)
		if look != PairLive || !motion {
			p.Fill(code, ink, 0)
			return
		}
		t := float32(math.Mod(sec, 6)/6)*1.6 - .3
		sheen := pairInk.Mix(ui.RGB(10, 132, 255), .35)
		p.FillGradient(code, ui.LinearGradient{Angle: 135, Stops: []ui.GradientStop{
			{Color: ink, At: 0},
			{Color: ink, At: clamp01(t - .12)},
			{Color: sheen, At: clamp01(t)},
			{Color: ink, At: clamp01(t + .12)},
			{Color: ink, At: 1},
		}}, 0)
	})
	if motion && (look == PairLive || look == PairWaiting || look == PairDone && fade > 0) {
		p.AnimationFrameRate(30)
	}
}

// drawPairFace is the disc's white face with a hole for each dot: the
// code's (round dots, the finders as rounded rings) and, outside its
// quiet zone, the rim's, a halftone of the code's grid shrinking
// outwards. With no code (waiting, paired) the halftone fills the disc.
func drawPairFace(p *ui.Painter, k *Tokens, g pairGeom, on []bool, look PairLook) {
	if k.Dark {
		p.FillPath((&ui.Path{}).Circle(g.cx, g.cy, g.R+6), ui.RGBA(255, 255, 255, .05))
	}
	face := (&ui.Path{}).Circle(g.cx, g.cy, g.R)
	m, n := g.m, g.n
	code := n > 0 && look != PairDone
	reach := int((g.R-g.half)/m) + 1
	for gy := -pairQuiet - reach; gy < g.grid+pairQuiet+reach; gy++ {
		for gx := -pairQuiet - reach; gx < g.grid+pairQuiet+reach; gx++ {
			inside := gx >= -pairQuiet && gx < g.grid+pairQuiet && gy >= -pairQuiet && gy < g.grid+pairQuiet
			if code && inside {
				continue
			}
			x, y := g.x0+(float32(gx)+.5)*m, g.y0+(float32(gy)+.5)*m
			rho := float32(math.Hypot(float64(x-g.cx), float64(y-g.cy)))
			edge := clamp01((g.R - m*.9 - rho) / (m * 2.5)) // soft at the disc's edge
			var rd float32
			if code {
				rd = m * .4 * (1 - .45*clamp01((rho-g.half)/(g.R-g.half))) * edge
			} else {
				rd = m * .4 * (1 - .5*rho/g.R) * edge
			}
			if rd >= m*.1 {
				face.Circle(x, y, rd)
			}
		}
	}
	if code {
		// Where a module is under 3 pixels (a 1x display), fuller dots,
		// which a camera still tells apart from the gaps.
		dot := m * .43
		if m*p.Scale() < 3 {
			dot = m * .5
		}
		finder := func(x, y int) bool {
			return (x < 7 && y < 7) || (x >= n-7 && y < 7) || (x < 7 && y >= n-7)
		}
		for y := range n {
			for x := range n {
				if on[y*n+x] && !finder(x, y) {
					face.Circle(g.x0+(float32(x)+.5)*m, g.y0+(float32(y)+.5)*m, dot)
				}
			}
		}
		for _, f := range [][2]int{{0, 0}, {n - 7, 0}, {0, n - 7}} {
			fx, fy := g.x0+float32(f[0])*m, g.y0+float32(f[1])*m
			roundSquare(face, fx, fy, 7*m, 2.3*m)
			roundSquare(face, fx+m, fy+m, 5*m, 1.5*m)
			roundSquare(face, fx+2*m, fy+2*m, 3*m, 1*m)
		}
	}
	p.FillPath(face.FillRule(ui.EvenOdd), ui.RGB(255, 255, 255))
	p.StrokePath((&ui.Path{}).Circle(g.cx, g.cy, g.R-.25), .5, ui.RGBA(0, 0, 0, .08))
}

// drawPairCheck is the paired look: a green disc and a check drawing
// themselves in.
func drawPairCheck(p *ui.Painter, k *Tokens, g pairGeom, since time.Time, motion bool) {
	t := float32(1)
	if motion {
		t = min(1, float32(p.Now().Sub(since).Seconds())/.5)
	}
	s := g.R * .3
	p.FillPath((&ui.Path{}).Circle(g.cx, g.cy, s*easeOut(t)), k.Green)
	if t > .3 {
		check := (&ui.Path{}).MoveTo(g.cx-s*.42, g.cy+s*.02).LineTo(g.cx-s*.1, g.cy+s*.34).LineTo(g.cx+s*.46, g.cy-s*.3)
		check.Cap(ui.RoundCap).Join(ui.RoundJoin).Trim(0, min(1, (t-.3)/.7))
		p.StrokePath(check, s*.16, ui.RGB(255, 255, 255))
	}
	if t < 1 {
		p.AnimationFrame()
	}
}

// roundSquare adds a square of side s at (x, y) with corners of radius rd.
func roundSquare(p *ui.Path, x, y, s, rd float32) {
	const kk = 0.5522847498
	c := rd * (1 - kk)
	p.MoveTo(x+rd, y).LineTo(x+s-rd, y).CubeTo(x+s-c, y, x+s, y+c, x+s, y+rd).
		LineTo(x+s, y+s-rd).CubeTo(x+s, y+s-c, x+s-c, y+s, x+s-rd, y+s).
		LineTo(x+rd, y+s).CubeTo(x+c, y+s, x, y+s-c, x, y+s-rd).
		LineTo(x, y+rd).CubeTo(x, y+c, x+c, y, x+rd, y).Close()
}

func clamp01(v float32) float32 { return max(0, min(1, v)) }

func easeOut(t float32) float32 { return 1 - (1-t)*(1-t)*(1-t) }
