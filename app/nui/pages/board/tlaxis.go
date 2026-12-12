package board

import (
	"math"
	"sort"
)

// The timeline's axis: time to pixels, piecewise. The stretches with work
// in them keep their scale; a long stretch with none between them is
// compressed to a break of tlBreakW pixels, marked on the ruler, so that a
// minute's burst in a week-wide view is still a bar and not a sliver. The
// same axis serves every range (自动, 2 hours, today, this week).

const (
	tlBreakW = 24 // a compressed stretch, at every zoom
	tlMinBar = 6  // the narrowest bar drawn
)

// tlSeg is a stretch kept at scale: its times (ms) and where it starts (px).
type tlSeg struct {
	t0, t1 float64
	x0     float32
}

type tlAxis struct {
	segs []tlSeg
	k    float64 // pixels per millisecond inside a stretch
}

// tlSegments are the stretches of [t0, t1] to keep at scale, given the
// times with activity (working spans, events as points). Each activity
// is padded; what lies closer than the gap threshold joins one stretch;
// the start of the range and the last moments before now are always
// kept. Times are whole minutes, so that the stretches hold still while
// now moves on.
func tlSegments(acts [][2]float64, t0, t1 float64) [][2]float64 {
	if t1 <= t0 {
		return [][2]float64{{t0, t0 + 1}}
	}
	minute := 60e3
	t0r := math.Floor(t0/minute) * minute
	span := t1 - t0r
	// Fixed paddings: grown with the range, a week's kept hours of
	// padding squeezed a minute's burst back to a sliver.
	pad, tail := 5*minute, 10*minute
	gapMin := math.Max(20*minute, math.Round(span*0.03/minute)*minute)
	iv := [][2]float64{{t0, math.Min(t1, t0+tail)}, {math.Max(t0, t1-tail), t1}}
	for _, a := range acts {
		s := math.Floor(a[0]/minute)*minute - pad
		e := math.Ceil(a[1]/minute)*minute + pad
		s, e = math.Max(s, t0), math.Min(e, t1)
		if e > s {
			iv = append(iv, [2]float64{s, e})
		}
	}
	sort.Slice(iv, func(i, j int) bool { return iv[i][0] < iv[j][0] })
	out := [][2]float64{iv[0]}
	for _, x := range iv[1:] {
		last := &out[len(out)-1]
		if x[0]-last[1] < gapMin {
			last[1] = math.Max(last[1], x[1])
			continue
		}
		out = append(out, x)
	}
	return out
}

// newAxis lays the stretches out at k pixels per millisecond.
func newAxis(segs [][2]float64, k float64) tlAxis {
	ax := tlAxis{k: k}
	var x float32
	for i, s := range segs {
		if i > 0 {
			x += tlBreakW
		}
		ax.segs = append(ax.segs, tlSeg{t0: s[0], t1: s[1], x0: x})
		x += float32((s[1] - s[0]) * k)
	}
	return ax
}

// fitK is the scale at which the stretches and their breaks fill w pixels.
func fitK(segs [][2]float64, w float32) float64 {
	var d float64
	for _, s := range segs {
		d += s[1] - s[0]
	}
	room := float64(w) - float64(len(segs)-1)*tlBreakW
	if d <= 0 || room <= 1 {
		return 1e-9
	}
	return room / d
}

// width is the axis's length in pixels, from its start to now.
func (ax tlAxis) width() float32 {
	if len(ax.segs) == 0 {
		return 0
	}
	l := ax.segs[len(ax.segs)-1]
	return l.x0 + float32((l.t1-l.t0)*ax.k)
}

// x is where a time is: in a stretch at scale, in a break proportionally
// across it, outside the range carried on at scale.
func (ax tlAxis) x(ms float64) float32 {
	if len(ax.segs) == 0 {
		return 0
	}
	if f := ax.segs[0]; ms < f.t0 {
		return f.x0 + float32((ms-f.t0)*ax.k)
	}
	for i, s := range ax.segs {
		if ms <= s.t1 {
			return s.x0 + float32((ms-s.t0)*ax.k)
		}
		if i+1 < len(ax.segs) {
			n := ax.segs[i+1]
			if ms < n.t0 {
				end := s.x0 + float32((s.t1-s.t0)*ax.k)
				return end + tlBreakW*float32((ms-s.t1)/(n.t0-s.t1))
			}
		}
	}
	l := ax.segs[len(ax.segs)-1]
	return l.x0 + float32((ms-l.t0)*ax.k)
}

// time is the inverse of x: the time at a pixel.
func (ax tlAxis) time(px float32) float64 {
	if len(ax.segs) == 0 {
		return 0
	}
	if f := ax.segs[0]; px < f.x0 {
		return f.t0 + float64(px-f.x0)/ax.k
	}
	for i, s := range ax.segs {
		end := s.x0 + float32((s.t1-s.t0)*ax.k)
		if px <= end {
			return s.t0 + float64(px-s.x0)/ax.k
		}
		if i+1 < len(ax.segs) && px < ax.segs[i+1].x0 {
			n := ax.segs[i+1]
			return s.t1 + (n.t0-s.t1)*float64((px-end)/tlBreakW)
		}
	}
	l := ax.segs[len(ax.segs)-1]
	return l.t0 + float64(px-l.x0)/ax.k
}

// breaks are where each break starts, in pixels.
func (ax tlAxis) breaks() []float32 {
	var out []float32
	for i := 1; i < len(ax.segs); i++ {
		p := ax.segs[i-1]
		out = append(out, p.x0+float32((p.t1-p.t0)*ax.k))
	}
	return out
}

// tlTick is a mark on the ruler; dated: the first after a break that
// skipped to another day, which says its date as well.
type tlTick struct {
	ms    float64
	x     float32
	dated bool
}

// ticks are the ruler's marks every stepMs (at local whole steps: off is
// the zone's offset in ms), in each stretch, up to past ms beyond now;
// none closer to the one before than minPx, so labels never overlap
// across a break.
func (ax tlAxis) ticks(stepMs, off, past float64, minPx float32, sameDay func(a, b float64) bool) []tlTick {
	var out []tlTick
	last := float32(math.Inf(-1))
	prevMs := math.NaN()
	for i, s := range ax.segs {
		end := s.t1
		if i == len(ax.segs)-1 {
			end += past
		}
		for tk := math.Ceil((s.t0+off)/stepMs)*stepMs - off; tk <= end; tk += stepMs {
			x := ax.x(tk)
			if x-last < minPx {
				continue
			}
			dated := i > 0 && !math.IsNaN(prevMs) && !sameDay(prevMs, tk) && len(out) > 0 && out[len(out)-1].ms < s.t0
			out = append(out, tlTick{ms: tk, x: x, dated: dated})
			last, prevMs = x, tk
		}
	}
	return out
}
