package nui

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr/coding"

	"paddock/app/client"
	"paddock/app/shellicons"
)

// The pairing code: a QR code on a plain white rounded plate, in either
// theme (cameras read dark on light). The short code (pairing.ShortVersion,
// about 74 characters) is a version 5 code at level Q, 37 modules a side:
// round dots, the three finders as slightly rounded rings, and Paddock's
// mark on a small cleared plate in its middle (under 4% of the code, where
// level Q restores up to 25% of it). The long code, for phones before 0.0.8 (the
// compatibility code), is drawn plain: square modules at level L, no mark,
// since at 77 to 93 modules it has no room to spare. Nothing moves on the
// code; the looks change quietly (waiting, expired, a check once paired).

// PairLook is what the code shows.
type PairLook int

const (
	PairLive    PairLook = iota // the code, to scan
	PairWaiting                 // a code is being made: the plate and the mark
	PairExpired                 // the code's time ran out: faded
	PairDone                    // a device paired: a check
)

// The quiet zone in modules: the standard's four for the long code, which
// needs every pixel; six for the short one, so that a dark page round the
// plate stays well away from its finders (a camera's local threshold
// reaches that far).
const (
	pairQuiet      = 4
	pairQuietShort = 6
)

// pairInk is the code's dots: near black with a little blue.
var pairInk = style.RGB(22, 26, 38)

// pairQR is an encoded code: n modules a side, on[y*n+x] dark; mark, the
// modules a side cleared in the middle for the mark (0: none); quiet, its
// quiet zone in modules.
type pairQR struct {
	url   string
	n     int
	on    []bool
	mark  int
	quiet int
}

// pairCodeOf is the last link encoded, kept: the view builds often.
var pairCodeOf pairQR

// pairModules encodes url: a short code at level Q with room for the mark,
// anything else (the long code) at level L, plain.
func pairModules(url string) pairQR {
	if url == "" {
		return pairQR{}
	}
	if pairCodeOf.url == url {
		return pairCodeOf
	}
	var q pairQR
	if client.IsShortPairCode(url) {
		// Three segments: the lower-case prefix as bytes, the upper-case
		// body as alphanumerics, a relay query as bytes.
		pre := url[:len(client.ShortPairPrefix)]
		body, query, hasQuery := strings.Cut(url[len(pre):], "?")
		segs := []coding.Encoding{coding.String(pre), coding.Alpha(strings.ToUpper(body))}
		if hasQuery {
			segs = append(segs, coding.String("?"+query))
		}
		q = encodeQR(segs, coding.Q)
		// The mark's plate: 7 modules a side, centred (3.6% of version 5,
		// 2.9% of 6: room to spare for misread dots). From version 7 an
		// alignment pattern sits in the middle, which must not be covered:
		// no mark there (only a code naming a relay of one's own gets so
		// long).
		if q.n > 0 && q.n <= 41 {
			q.mark = 7
		}
		q.quiet = pairQuietShort
	}
	if q.n == 0 {
		q = encodeQR([]coding.Encoding{coding.String(url)}, coding.L)
		q.quiet = pairQuiet
	}
	q.url = url
	pairCodeOf = q
	return q
}

// encodeQR encodes segs in the smallest version that holds them at level
// l, with the mask the standard's penalty rules pick (rsc.io/qr's Encode
// always uses mask 0, which on some codes leaves finder-like patterns).
func encodeQR(segs []coding.Encoding, l coding.Level) pairQR {
	for v := coding.Version(coding.MinVersion); v <= coding.MaxVersion; v++ {
		bits := 0
		for _, s := range segs {
			bits += s.Bits(v)
		}
		if bits > v.DataBytes(l)*8 {
			continue
		}
		var best pairQR
		bestScore := -1
		for m := coding.Mask(0); m < 8; m++ {
			plan, err := coding.NewPlan(v, l, m)
			if err != nil {
				return pairQR{}
			}
			code, err := plan.Encode(segs...)
			if err != nil {
				return pairQR{}
			}
			q := pairQR{n: code.Size, on: make([]bool, code.Size*code.Size)}
			for y := range q.n {
				for x := range q.n {
					q.on[y*q.n+x] = code.Black(x, y)
				}
			}
			if s := qrPenalty(q.n, q.on); bestScore < 0 || s < bestScore {
				best, bestScore = q, s
			}
		}
		return best
	}
	return pairQR{}
}

// qrPenalty is ISO 18004's mask penalty (N1 to N4): runs, blocks,
// finder-like patterns, and the balance of dark and light.
func qrPenalty(n int, on []bool) int {
	at := func(x, y int, row bool) bool {
		if row {
			return on[y*n+x]
		}
		return on[x*n+y]
	}
	score := 0
	for _, row := range []bool{true, false} {
		for y := range n {
			run := 1
			for x := 1; x <= n; x++ {
				if x < n && at(x, y, row) == at(x-1, y, row) {
					run++
					continue
				}
				if run >= 5 {
					score += 3 + run - 5
				}
				run = 1
			}
			for x := 0; x+7 <= n; x++ {
				// 1:1:3:1:1 with four light modules on one side.
				pat := []bool{true, false, true, true, true, false, true}
				match := true
				for i := 0; match && i < 7; i++ {
					match = at(x+i, y, row) == pat[i]
				}
				if !match {
					continue
				}
				light := func(from, to int) bool {
					for i := from; i < to; i++ {
						if i >= 0 && i < n && at(i, y, row) {
							return false
						}
					}
					return true
				}
				if light(x-4, x) || light(x+7, x+11) {
					score += 40
				}
			}
		}
	}
	dark := 0
	for y := range n {
		for x := range n {
			if on[y*n+x] {
				dark++
			}
			if x+1 < n && y+1 < n {
				c := on[y*n+x]
				if on[y*n+x+1] == c && on[(y+1)*n+x] == c && on[(y+1)*n+x+1] == c {
					score += 3
				}
			}
		}
	}
	pct := dark * 100 / (n * n)
	dev := pct - 50
	if dev < 0 {
		dev = -dev
	}
	return score + dev/5*10
}

// PairCode draws url's code on its plate, size points across; since is
// when the look began (the paired check draws itself from then). It
// follows all three.
func PairCode(url func() string, look func() PairLook, since func() time.Time, size float32) ui.Element {
	c := ui.Current()
	k := Tok()
	type state struct {
		url  string
		look PairLook
	}
	return ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Label(func() string {
		if look() == PairLive && url() != "" {
			return T("Pairing code")
		}
		return ""
	}).Children(func() {
		ui.DynamicOn(func() state { return state{url(), look()} }, func(st state) {
			q := pairModules(st.url)
			ui.Box().Style(fillAll).PassThrough(true).Cache().Draw(func(p *ui.Painter, r ui.Rect) {
				drawPairCode(p, pairGeometry(p, r, q), q, st.look)
			})
			g := float32(0) // the mark's size; none on the long code
			if q.n > 0 && q.mark > 0 {
				g = size / float32(q.n+2*q.quiet) * float32(q.mark-1)
			} else if q.n == 0 && st.look == PairWaiting {
				g = size * .2
			}
			if s := shellicons.Logo("paddock"); s != nil && g > 0 && st.look != PairDone {
				ink := pairInk
				if st.look != PairLive {
					ink = style.RGB(160, 164, 172)
				}
				ui.Box().Style(fillAll, style.Align(style.Center), style.Justify(style.Center)).PassThrough(true).Children(func() {
					ui.Icon(s).Style(style.Width(g), style.Height(g), style.TextColor(ink))
				})
			}
			if st.look == PairDone {
				hidden := c.WindowHidden()
				ui.Box().Style(fillAll).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
					drawPairCheck(p, k, r, since(), !p.ReduceMotion() && !hidden.Peek())
				})
			}
		})
	})
}

// pairGeom places the code on its plate.
type pairGeom struct {
	plate  ui.Rect
	n      int
	m      float32 // a module
	x0, y0 float32 // the code's top left
}

// pairGeometry fits the code and its quiet zone in the plate, on whole
// pixels: a module of 4.2 pixels drifts against the screen's, and dots
// blurred across two are what decoders misread.
func pairGeometry(p *ui.Painter, r ui.Rect, q pairQR) pairGeom {
	n := q.n
	side := min(r.W, r.H)
	g := pairGeom{plate: ui.Rect{X: r.X + (r.W-side)/2, Y: r.Y + (r.H-side)/2, W: side, H: side}, n: n}
	if n == 0 {
		return g
	}
	px := p.Scale()
	g.m = float32(math.Floor(float64(side/float32(n+2*q.quiet)*px))) / px
	snap := func(v float32) float32 { return float32(math.Round(float64(v*px))) / px }
	g.x0 = snap(g.plate.X + (side-float32(n)*g.m)/2)
	g.y0 = snap(g.plate.Y + (side-float32(n)*g.m)/2)
	return g
}

// drawPairCode is the plate and the code's modules: round dots and ringed
// finders with the mark's plate cleared (the short code), or square
// modules (the long one). Expired, the code fades; paired, it goes.
func drawPairCode(p *ui.Painter, g pairGeom, q pairQR, look PairLook) {
	pl := g.plate
	p.Fill(pl, style.RGB(255, 255, 255), pl.W*.07)
	edge := &ui.Path{}
	roundRect(edge, pl.X+.25, pl.Y+.25, pl.W-.5, pl.W*.07)
	p.StrokePath(edge, .5, style.RGBA(0, 0, 0, .1))
	n, m := q.n, g.m
	if n == 0 || look == PairDone || look == PairWaiting {
		return
	}
	ink := pairInk
	if look == PairExpired {
		ink = pairInk.Alpha(.12)
	}
	path := &ui.Path{}
	finder := func(x, y int) bool {
		return (x < 7 && y < 7) || (x >= n-7 && y < 7) || (x < 7 && y >= n-7)
	}
	lo, hi := (n-q.mark)/2, (n+q.mark)/2 // the mark's plate, cleared
	cleared := func(x, y int) bool { return q.mark > 0 && x >= lo && x < hi && y >= lo && y < hi }
	round := q.mark > 0
	// Under 8 pixels a module (a 1x display), fuller dots, which a camera
	// still tells apart from the gaps.
	dot := m * .45
	if m*p.Scale() < 8 {
		dot = m * .5
	}
	for y := range n {
		for x := range n {
			if !q.on[y*n+x] || finder(x, y) || cleared(x, y) {
				continue
			}
			mx, my := g.x0+float32(x)*m, g.y0+float32(y)*m
			if round {
				path.Circle(mx+m/2, my+m/2, dot)
			} else {
				roundRect(path, mx, my, m, 0)
			}
		}
	}
	for _, f := range [][2]int{{0, 0}, {n - 7, 0}, {0, n - 7}} {
		fx, fy := g.x0+float32(f[0])*m, g.y0+float32(f[1])*m
		if round {
			// Rounded only a little: quirc-style decoders take a finder's
			// corners for the grid's, and with rounder ones (and the mark's
			// erasure) misread the middle of the code.
			roundRect(path, fx, fy, 7*m, .6*m)
			roundRect(path, fx+m, fy+m, 5*m, .35*m)
			roundRect(path, fx+2*m, fy+2*m, 3*m, .25*m)
		} else {
			roundRect(path, fx, fy, 7*m, 0)
			roundRect(path, fx+m, fy+m, 5*m, 0)
			roundRect(path, fx+2*m, fy+2*m, 3*m, 0)
		}
	}
	p.FillPath(path.FillRule(ui.EvenOdd), ink)
}

// drawPairCheck is the paired look: a green disc and a check drawing
// themselves in.
func drawPairCheck(p *ui.Painter, k *Tokens, r ui.Rect, since time.Time, motion bool) {
	t := float32(1)
	if motion {
		t = min(1, float32(p.Now().Sub(since).Seconds())/.5)
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	s := min(r.W, r.H) * .15
	p.FillPath((&ui.Path{}).Circle(cx, cy, s*easeOut(t)), k.Green)
	if t > .3 {
		check := (&ui.Path{}).MoveTo(cx-s*.42, cy+s*.02).LineTo(cx-s*.1, cy+s*.34).LineTo(cx+s*.46, cy-s*.3)
		check.Cap(ui.RoundCap).Join(ui.RoundJoin).Trim(0, min(1, (t-.3)/.7))
		p.StrokePath(check, s*.16, style.RGB(255, 255, 255))
	}
	if t < 1 {
		p.AnimationFrame()
	}
}

// roundRect adds a square of side s at (x, y) with corners of radius rd
// (0: square corners).
func roundRect(p *ui.Path, x, y, s, rd float32) {
	if rd <= 0 {
		p.MoveTo(x, y).LineTo(x+s, y).LineTo(x+s, y+s).LineTo(x, y+s).Close()
		return
	}
	const kk = 0.5522847498
	c := rd * (1 - kk)
	p.MoveTo(x+rd, y).LineTo(x+s-rd, y).CubeTo(x+s-c, y, x+s, y+c, x+s, y+rd).
		LineTo(x+s, y+s-rd).CubeTo(x+s, y+s-c, x+s-c, y+s, x+s-rd, y+s).
		LineTo(x+rd, y+s).CubeTo(x+c, y+s, x, y+s-c, x, y+s-rd).
		LineTo(x, y+rd).CubeTo(x, y+c, x+c, y, x+rd, y).Close()
}

func easeOut(t float32) float32 { return 1 - (1-t)*(1-t)*(1-t) }
