package board

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The board's timeline view: a fixed column of lane heads on the left
// (logo, name, status dot); on the right a time area that scrolls and
// zooms sideways, with a ruler whose labels never overlap and a "now"
// line. Lanes come in project segments with folding heads, each team
// under a summary row (time working, time waiting for you, cost). Each
// agent's row shows its states (client.StateSpans, from the Hub's status
// history): working a solid bar labelled with its step, waiting for you
// orange, idle a thin line, asleep nothing; marks on it for delegations,
// reports, merges and errors (a click opens the conversation). The range
// is 自动 by default, from the earliest activity in view to now fitted to
// the width with now at the right edge, stretches with no work compressed
// to breaks (tlaxis.go); the toolbar jumps to 2 hours, Today or This
// week. Agents with nothing
// in the range fold into one line per team, and sub-agents whose work is
// over into their parent's row. Team messages are thin vertical lines
// between lanes. Every row is the same height.

const (
	tlRow   = 32
	tlHead  = 216
	tlRuler = 32
	tlMinPx = 72
	tlPadR  = 36 // room after "now", for its label
)

// timelineState is the timeline's range, zoom and scroll, kept while the
// app runs.
type timelineState struct {
	rng    *ui.Signal[string]  // "" 自动 (the earliest activity to now) | "2h" | "today" | "week"
	ppm    *ui.Signal[float64] // pixels per millisecond; 0: fitted
	scroll *ui.ScrollState
}

func newTimelineState() *timelineState {
	return &timelineState{rng: ui.NewSignal(""), ppm: ui.NewSignal(0.0), scroll: ui.NewScrollState()}
}

// fit shows the whole range again.
func (ts *timelineState) fit() {
	ts.ppm.Set(0)
	ts.scroll.ScrollTo(0, ts.scroll.Y())
}

func (ts *timelineState) choose(rng string) {
	ts.rng.Set(rng)
	ts.fit()
}

// tlOpts shape the timeline: the board's page, or the overview's compact
// widget (the last hours, no controls, no wheel or keys of its own).
type tlOpts struct {
	compact bool
	hours   int
}

// tlView is a timeline shown.
type tlView struct {
	p  *nui.Page
	st *state
	ts *timelineState
	o  tlOpts
	d  *ui.Memo[*tlData]
	s  *ui.Memo[tlScale]
}

func timeline(p *nui.Page, agents func() []client.Agent) {
	timelineView(p, agents, stateOf(p.App).tl, tlOpts{})
}

func timelineView(p *nui.Page, agents func() []client.Agent, ts *timelineState, o tlOpts) {
	v := &tlView{p: p, st: stateOf(p.App), ts: ts, o: o}
	win := ui.Current().Size()
	var box ui.Element
	v.d = ui.NewMemoFunc(func() *tlData {
		var fold map[string]bool
		if !o.compact { // the widget shows the teams at work, unfolded, and folds nothing of the board's
			fold = v.st.tlFold.Get()
		}
		w := p.Workspace()
		if w == nil {
			w = &client.Workspace{}
		}
		return tlDataOf(w, agents(), ts.rng.Get(), fold, o)
	}, nil)
	v.s = ui.NewMemoFunc(func() tlScale {
		width := box.Size().Get().Width
		if !o.compact {
			width -= nui.ScrollGutter
		}
		if width <= tlHead {
			width = win.Get().Width - nui.NavW - nui.AsideW - 60
		}
		return v.d.Get().scale(ts.ppm.Get(), width)
	}, nil)
	ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
		if o.compact {
			// No scrolling of its own: the overview scrolls the page.
			ui.Box().Ref(&box).Style(style.Grow(1), style.MinHeight(0), style.Overflow(style.Clip)).Children(v.content)
			return
		}
		ui.Shortcut(ui.Cmd, ui.KeyMinus, func() { v.zoom(0.8, -1) })
		ui.Shortcut(ui.Cmd, ui.KeyEqual, func() { v.zoom(1.25, -1) })
		ui.Shortcut(ui.Cmd, ui.Key0, ts.fit)
		ui.ScrollView().Ref(&box).Style(style.Overflow(style.ScrollBoth), style.Grow(1), style.Padding(0, nui.ScrollGutter, nui.ScrollGutter, 0)).TrackScroll(ts.scroll).
			OnPinch(func(e ui.Pinch) { v.zoom(float64(e.Scale), e.X-tlHead) }).
			OnScroll(func(e ui.ScrollEvent) bool {
				if e.Mods&(ui.Ctrl|ui.Super) == 0 {
					return nui.ScrollSideways(ts.scroll, e)
				}
				// Either key, as on the graph: a browser sends a touchpad's
				// pinch as scrolling with Control, which is Super there on a
				// Mac. A touchpad's fine steps at 0.01; a mouse notch (~100
				// px) by about a fifth, as on the graph.
				_, dy := e.Distance()
				rate := 0.0022
				if e.Precise || math.Abs(float64(dy)) < 50 {
					rate = 0.01 // a touchpad, however the browser flagged it
				}
				v.zoom(math.Exp(-float64(dy)*rate), e.X-tlHead)
				return true
			}).Children(v.content)
		v.controls()
	})
}

// zoom zooms by f, keeping the time at px (in the time area; below 0 its
// middle) where it is.
func (v *tlView) zoom(f float64, px float32) {
	s, segs := v.s.Get(), v.d.Get().segs
	if px < 0 {
		px = v.room() / 2
	}
	x, _, ok := v.ts.scroll.Target() // a pinch sends several small steps a frame, and each builds on the last
	if !ok {
		x = v.ts.scroll.X()
	}
	at := s.time(x + px)
	k := math.Min(math.Max(s.k*f, s.fit), 2.0/1000)
	if k <= s.fit {
		v.ts.ppm.Set(0)
	} else {
		v.ts.ppm.Set(k)
	}
	v.ts.scroll.ScrollTo(max(0, newAxis(segs, k).x(at)-px), v.ts.scroll.Y())
}

// room is the width of the time area in view.
func (v *tlView) room() float32 {
	s := v.s.Get()
	return max(1, s.total-v.ts.scroll.MaxX())
}

// controls are the zoom, at the bottom right (the range is in the board's
// toolbar).
func (v *tlView) controls() {
	k := nui.Tok()
	btn := func(tip string, click, body func()) {
		tip = nui.KeysText(tip)
		ui.ButtonBase().Style(style.MinWidth(28), style.Height(28), style.Radius(6), style.Padding(0, 6), style.TextColor(k.Text2), style.Hover(style.Background(k.Hover), style.TextColor(k.Text))).
			Label(tip).Tooltip(tip).Children(body).OnClick(click)
	}
	nui.Glass(ui.Row().Style(style.Position(style.Absolute), style.Right(16), style.Bottom(16), style.Height(32), style.Padding(0, 2), style.Radius(nui.RBtn), style.Align(style.Center))).
		Style(style.Background(barBG()), style.ZIndex(6)).Children(func() {
		btn(nui.T("Zoom out (⌘−)"), func() { v.zoom(0.8, -1) }, func() { nui.Icon("minus", 14) })
		btn(nui.T("Zoom in (⌘+)"), func() { v.zoom(1.25, -1) }, func() { nui.Icon("plus", 14) })
		ui.Box().Style(style.Width(1), style.Height(16), style.Margin(0, 2), style.Background(k.Hairline))
		btn(nui.T("Fit to window (⌘0)"), v.ts.fit, func() { ui.Text(nui.T("Fit")).Style(style.FontSize(nui.FSSm)) })
	})
}

// The sticky ruler and lane heads paint over the bars that scroll under
// them, so they are opaque: the board panel's own color (its glass), and
// for the heads that with the frost of cards over it, as the panels' glass
// (not a flat grey).
func panelBG() style.Color { k := nui.Tok(); return k.GlassBG.Over(k.SheetBG) }
func headBG() style.Color  { return nui.Tok().FrostBG.Over(panelBG()) }

func (v *tlView) x(at func() float64) func() float32 {
	return func() float32 { return v.s.Get().x(at()) }
}

func (v *tlView) total() float32  { return v.s.Get().total }
func (v *tlView) height() float32 { return v.s.Get().height }

func (v *tlView) content() {
	ui.Column().Style(style.Width(func() float32 { return tlHead + v.total() }), style.Height(func() float32 { return tlRuler + v.height() })).Children(func() {
		v.ruler()
		ui.Column().Style(style.Height(v.height)).Children(func() {
			v.grid()
			ui.For(func() []tlRowT { return slices.Clone(v.d.Get().rows) }, func(r tlRowT) string { return fmt.Sprint(r.kind, r.key) }, func(r tlRowT) {
				switch r.kind {
				case rowSeg:
					v.segRow(r)
				case rowTeam:
					v.teamRow(r)
				case rowQuiet:
					v.quietRow(r)
				default:
					v.lane(r)
				}
			})
		})
	})
}

// ruler is stuck to the top; its corner stuck to the left too.
func (v *tlView) ruler() {
	k := nui.Tok()
	// On the board the range is the toolbar's (its chosen button says it):
	// the ruler's corner is left empty there; the compact timeline has no
	// toolbar and says its hours.
	corner := ""
	if v.o.compact {
		corner = nui.T("Last {0} hours", max(1, v.o.hours))
	}
	small := style.Of(style.FontSize(nui.FSXs), style.TextColor(k.Text3))
	ui.Row().Style(style.Height(tlRuler), style.Position(style.Sticky), style.Top(0), style.ZIndex(4), style.Background(panelBG()), style.BorderColor(k.Hairline), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Row().Style(style.Width(tlHead), style.Height(tlRuler), style.NoShrink(true), style.Padding(0, 16), style.Align(style.Center), style.Position(style.Sticky), style.Left(0), style.ZIndex(5), style.Background(headBG()), style.BorderColor(k.Hairline), style.BorderWidth(0, 1, 0, 0)).Children(func() {
			if corner != "" {
				ui.Text(corner).Style(small, style.SingleLine(true))
			}
		})
		ui.Box().Style(style.Width(v.total), style.Height(tlRuler), style.NoShrink(true)).Children(func() {
			type tick struct {
				x    float32
				text string
			}
			ui.For(func() []tick {
				s := v.s.Get()
				var out []tick
				for _, tk := range s.marks {
					out = append(out, tick{tk.x, s.label(tk)})
				}
				return out
			}, func(t tick) string { return t.text }, func(t tick) {
				ui.Row().Style(style.Position(style.Absolute), style.Left(t.x), style.Top(0), style.Bottom(0), style.Padding(0, 0, 0, 6), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Bottom(0), style.Width(1), style.Height(8), style.Background(k.Hairline))
					ui.Text(t.text).Style(small, style.NoWrap(true))
				})
			})
			// The breaks: a mark where idle time was left out, its length in the tooltip.
			type gap struct {
				x    float32
				idle string
			}
			ui.For(func() []gap {
				s := v.s.Get()
				var out []gap
				for i, x := range s.breaks() {
					out = append(out, gap{x, longElapsed(time.Duration(s.segs[i+1].t0-s.segs[i].t1) * time.Millisecond)})
				}
				return out
			}, func(g gap) float32 { return g.x }, func(g gap) {
				ui.Box().Style(style.Position(style.Absolute), style.Left(g.x), style.Top(0), style.Width(tlBreakW), style.Height(tlRuler), style.ZIndex(1), style.Background(panelBG())).
					Tooltip(nui.T("{0} with no work, compressed", g.idle)).Draw(func(pt *ui.Painter, rc ui.Rect) { breakMark(pt, rc, k.Text3) })
			})
			kit.Fill(ui.Row().Style(style.Position(style.Absolute), style.Left(func() float32 { return v.s.Get().now }), style.TranslatePercent(-50, 0), style.Top(6), style.Height(20), style.Padding(0, 8), style.Align(style.Center)), k.Accent, 999).
				Style(style.ZIndex(2)).Children(func() {
				ui.Text(nui.T("now")).Style(style.FontSize(nui.FSXs), style.FontWeight(600), style.TextColor(k.AccentFG), style.NoWrap(true))
			})
		})
	})
}

// faintLine is the grid's and the rows' line: fainter than a hairline.
func faintLine() style.Color { return nui.Tok().Hairline.Alpha(.04) }

// grid is what is under the lanes: the ruler's lines, the breaks, now, and
// the messages between two lanes on screen, a thin vertical line at their
// time.
func (v *tlView) grid() {
	k := nui.Tok()
	g := ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(tlHead), style.Width(v.total), style.Height(v.height), style.ZIndex(-1)).PassThrough(true)
	g.Draw(func(pt *ui.Painter, rc ui.Rect) {
		d, s := v.d.Peek(), v.s.Peek()
		for _, tk := range s.marks {
			pt.Line(rc.X+tk.x, rc.Y, rc.X+tk.x, rc.Y+rc.H, 1, faintLine())
		}
		for _, bx := range s.breaks() {
			l := rc.X + bx
			pt.Fill(ui.Rect{X: l, Y: rc.Y, W: tlBreakW, H: rc.H}, k.Hover.Alpha(.04), 0)
			for _, x := range []float32{l + tlBreakW/2 - 3, l + tlBreakW/2 + 3} {
				pt.StrokePath((&ui.Path{}).MoveTo(x, rc.Y).LineTo(x, rc.Y+rc.H).Dash(0, 3, 3), 1, k.Hairline)
			}
		}
		at := map[string]float32{}
		for i, r := range d.rows {
			if r.kind == rowLane {
				at[r.key] = rc.Y + float32(i)*tlRow + tlRow/2
			}
		}
		for _, m := range d.w.Messages {
			y1, ok1 := at[m.From]
			y2, ok2 := at[m.To]
			if !ok1 || !ok2 || m.From == m.To {
				continue
			}
			x := rc.X + s.x(ms(m.Time))
			pt.Line(x, y1, x, y2, 1, k.Text3)
			pt.FillPath((&ui.Path{}).Circle(x, y1, 2.5), k.Text3)
			to := (&ui.Path{}).Circle(x, y2, 3.5)
			pt.FillPath(to, k.SegOn.Over(k.SheetBG))
			pt.StrokePath(to, 1.5, k.Text2)
		}
		pt.Line(rc.X+s.now, rc.Y, rc.X+s.now, rc.Y+rc.H, 1.5, k.Accent)
	})
	ui.Effect(func() {
		v.d.Get()
		v.s.Get()
		g.Repaint()
	})
}

// breakMark is the ruler's mark of a break: two slanted strokes.
func breakMark(pt *ui.Painter, rc ui.Rect, col style.Color) {
	cx, y0, y1 := rc.X+rc.W/2, rc.Y+rc.H/2-6, rc.Y+rc.H/2+6
	pt.Line(cx-5, y1, cx-1, y0, 1.5, col)
	pt.Line(cx+1, y1, cx+5, y0, 1.5, col)
}

// longElapsed is elapsed, with days for a long stretch: "3d 4h".
func longElapsed(d time.Duration) string {
	if d >= 24*time.Hour {
		h := int(d.Hours())
		return nui.T("{0}d {1}h", h/24, h%24)
	}
	return elapsed(d)
}

// tlRanges are the range choices in the toolbar: 自动, then the jumps.
func tlRanges() []string { return []string{"", "2h", "today", "week"} }

// rangeWord names the range on the toolbar.
func rangeWord(rng string) string {
	switch rng {
	case "2h":
		return nui.T("Last 2 hours")
	case "today":
		return nui.T("Today")
	case "week":
		return nui.T("This week")
	}
	return nui.T("Auto")
}

// sameWeek says whether t is within six days of now (a weekday names it).
func sameWeek(t, now time.Time) bool {
	d := t.Sub(now)
	return d > -24*time.Hour && d < 6*24*time.Hour
}

// eventLook is a mark's color and words.
func eventLook(k *nui.Tokens, kind string) (style.Color, string) {
	switch kind {
	case client.EventDelegated:
		return k.Accent, "Delegated"
	case client.EventDone:
		return k.Green, "Reported done"
	case client.EventBlocked:
		return k.Orange, "Blocked or failed"
	case client.EventMerged:
		return k.Gold, "Merged"
	}
	return k.Red, "Error"
}

func stateWord(s string) string {
	switch s {
	case client.StateWorking:
		return nui.T("Working")
	case client.StateWaiting:
		return nui.T("Waiting for you")
	}
	return nui.T("Idle")
}
