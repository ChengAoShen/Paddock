package board

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/pages/board/graph"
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

var tlSteps = func() []time.Duration {
	var out []time.Duration
	for _, m := range []int{1, 2, 5, 10, 15, 30, 60, 120, 180, 360, 720, 1440, 2880, 10080} {
		out = append(out, time.Duration(m)*time.Minute)
	}
	return out
}()

// timelineState is the timeline's zoom and scroll, kept while the app runs.
// tlFold are the project segments folded ("tl:<project>"), kept between
// launches (prefs.go).

type timelineState struct {
	ppm    float64 // pixels per millisecond; 0 until fitted
	scroll ui.ScrollState
	width  float32
	rng    string // "" 自动 (the earliest activity to now) | "2h" | "today" | "week"
}

// Timeline row kinds.
const (
	rowLane  = iota // an agent
	rowSeg          // a project's head
	rowTeam         // a team's summary
	rowQuiet        // a team's agents with nothing in the range, folded
)

type tlRowT struct {
	kind  int
	key   string
	title string
	n     int
	a     client.Agent
	sum   client.TaskSummary
	ended int // its program's sub-agents that are over, folded into it
}

// tlRange is where the range starts: the choice's, or for 自动 ("") the
// earliest work or wait of the agents in view, at most a week back and at
// least a quarter of an hour, in whole minutes.
func tlRange(rng string, agents []client.Agent, now time.Time) time.Time {
	switch rng {
	case "2h":
		return now.Add(-2 * time.Hour)
	case "today":
		y, m, d := now.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	case "week":
		return now.Add(-7 * 24 * time.Hour)
	}
	week := now.Add(-7 * 24 * time.Hour)
	from := now
	for _, a := range agents {
		for _, sp := range client.StateSpans(a, week, now) {
			if (sp.State == client.StateWorking || sp.State == client.StateWaiting) && sp.Start.Before(from) {
				from = sp.Start
			}
		}
	}
	if from.Before(week) {
		from = week
	}
	// A little room before the first bar, so that it does not start cut
	// at the edge.
	from = from.Add(-5 * time.Minute)
	if from.Before(week) {
		from = week
	}
	if now.Sub(from) < 15*time.Minute {
		from = now.Add(-15 * time.Minute)
	}
	return from.Truncate(time.Minute)
}

// tlActs are the times with work in them, the stretches the axis keeps at
// scale: working spans and the marks (a wait of days is no work).
func tlActs(agents []client.Agent, evs []client.TimelineEvent, from, now time.Time) [][2]float64 {
	var out [][2]float64
	for _, a := range agents {
		for _, sp := range client.StateSpans(a, from, now) {
			if sp.State == client.StateWorking {
				out = append(out, [2]float64{float64(sp.Start.UnixMilli()), float64(sp.End.UnixMilli())})
			}
		}
	}
	for _, e := range evs {
		t := float64(e.T.UnixMilli())
		out = append(out, [2]float64{t, t})
	}
	return out
}

// subOver: a sub-agent its program ran whose work is over.
func subOver(a client.Agent) bool {
	return a.Role == client.RoleSubagent && a.ParentID != "" &&
		(a.Ended || a.Status == client.StatusDone || a.Status == client.StatusStopped || a.Status == client.StatusIdle)
}

// activeIn says whether the agent worked or waited in [from, now], or is
// at work now.
func activeIn(a client.Agent, from, now time.Time) bool {
	switch a.Status {
	case client.StatusRunning, client.StatusStarting, client.StatusWaiting:
		return true
	}
	for _, sp := range client.StateSpans(a, from, now) {
		if sp.State == client.StateWorking || sp.State == client.StateWaiting {
			return true
		}
	}
	return false
}

func depth(a client.Agent) int {
	switch a.Role {
	case client.RoleLead, client.RoleAdvisor: // the advisor beside its lead, not under it
		return 0
	case client.RoleSubagent:
		return 2
	}
	return 1
}

// tlOpts shape the timeline: the board's page, or the overview's compact
// widget (the last hours, no controls, no wheel or keys of its own).
type tlOpts struct {
	compact bool
	hours   int
}

func timeline(c *ui.Context, p *nui.Page, w *client.Workspace, agents []client.Agent) {
	timelineView(c, p, w, agents, &pageStateOf(p.App).st.tl, tlOpts{})
}

func timelineView(c *ui.Context, p *nui.Page, w *client.Workspace, agents []client.Agent, ts *timelineState, o tlOpts) {
	k := nui.Tok(c)
	now := time.Now()
	fold := pageStateOf(p.App).tlFold
	if o.compact {
		fold = nil // the widget shows the teams at work, unfolded, and folds nothing of the board's
	}

	// Lanes: agents come sorted; a project and a tree take the place of
	// their first agent.
	projOf := map[string]string{}
	for _, t := range w.Tasks {
		projOf[t.ID] = t.ProjectID
	}
	at := map[string]int{}
	order := map[string]int{}
	for i, a := range agents {
		at[a.ID] = i
		if _, ok := order[a.TaskID]; !ok {
			order[a.TaskID] = len(order)
		}
	}
	var projects []string
	for _, a := range agents {
		if pid := projOf[a.TaskID]; !containsStr(projects, pid) {
			projects = append(projects, pid)
		}
	}
	from := tlRange(ts.rng, agents, now)
	if o.compact {
		from = now.Add(-time.Duration(max(1, o.hours)) * time.Hour)
	}
	sums := map[string]client.TaskSummary{}
	for _, t := range w.Tasks {
		sums[t.ID] = client.Summarize(w, t, now)
	}
	// Sub-agents whose work is over fold into their parent's row.
	ended := map[string]int{}
	for _, a := range append(append([]client.Agent(nil), w.EndedSubs...), agents...) {
		if subOver(a) {
			ended[a.ParentID]++
		}
	}
	var rows []tlRowT
	for _, pid := range projects {
		var lanes []client.Agent
		for _, a := range agents {
			if projOf[a.TaskID] == pid && !subOver(a) {
				lanes = append(lanes, a)
			}
		}
		sort.SliceStable(lanes, func(i, j int) bool {
			a, b := lanes[i], lanes[j]
			if order[a.TaskID] != order[b.TaskID] {
				return order[a.TaskID] < order[b.TaskID]
			}
			if depth(a) != depth(b) {
				return depth(a) < depth(b)
			}
			if aa, ba := a.Role == client.RoleAdvisor, b.Role == client.RoleAdvisor; aa != ba {
				return ba // the lead first, its advisor after it
			}
			return at[a.ID] < at[b.ID]
		})
		title := pid
		if title == "" {
			title = "—"
		}
		for _, pr := range w.Projects {
			if pr.ID == pid {
				title = pr.Name
			}
		}
		rows = append(rows, tlRowT{kind: rowSeg, key: pid, title: title, n: len(lanes)})
		if fold["tl:"+pid] {
			continue
		}
		for i := 0; i < len(lanes); {
			task := lanes[i].TaskID
			var active, quiet []client.Agent
			for ; i < len(lanes) && lanes[i].TaskID == task; i++ {
				if activeIn(lanes[i], from, now) {
					active = append(active, lanes[i])
				} else {
					quiet = append(quiet, lanes[i])
				}
			}
			rows = append(rows, tlRowT{kind: rowTeam, key: task, sum: sums[task], n: len(active) + len(quiet)})
			for _, a := range active {
				rows = append(rows, tlRowT{kind: rowLane, a: a, ended: ended[a.ID]})
			}
			if len(quiet) > 0 {
				if fold["quiet:"+task] {
					for _, a := range quiet {
						rows = append(rows, tlRowT{kind: rowLane, a: a, ended: ended[a.ID]})
					}
				}
				rows = append(rows, tlRowT{kind: rowQuiet, key: task, n: len(quiet)})
			}
		}
	}
	if o.compact {
		// The teams with work in the range and their agents at work.
		var kept []tlRowT
		for i, r := range rows {
			switch {
			case r.kind == rowLane:
				kept = append(kept, r)
			case r.kind == rowTeam && i+1 < len(rows) && rows[i+1].kind == rowLane:
				kept = append(kept, r)
			}
		}
		rows = kept
	}

	// The axis: the range's start to now, the stretches with no work in
	// them compressed to breaks (tlaxis.go); fitted, now is at the right edge.
	nowMs := float64(now.UnixMilli())
	t0 := float64(from.UnixMilli())
	evList := client.TimelineEvents(w, from)
	events := map[string][]client.TimelineEvent{}
	for _, e := range evList {
		events[e.AgentID] = append(events[e.AgentID], e)
	}
	segs := tlSegments(tlActs(agents, evList, from, now), t0, nowMs)

	width := ts.width
	if width <= tlHead {
		winW, _ := c.Size()
		width = winW - nui.NavW - nui.AsideW - 60
	}
	fk := fitK(segs, width-tlHead-tlPadR)
	// ts.ppm 0 is fitted: the whole range in view at any width, as now moves.
	kk := ts.ppm
	if kk < fk {
		kk = fk
	}
	ax := newAxis(segs, kk)
	total := float32(math.Max(float64(width-tlHead), float64(ax.width()+tlPadR)))
	x := ax.x

	zoomAt := func(f float64, px float32) {
		if px < 0 {
			px = (width - tlHead) / 2
		}
		// From the zoom as it is now, not as this frame began: a pinch
		// sends several small steps a frame, and each builds on the last.
		cur := math.Max(ts.ppm, fk)
		ms := newAxis(segs, cur).time(ts.scroll.X + px)
		nk := math.Min(math.Max(cur*f, fk), 2.0/1000)
		ts.ppm = nk
		if nk <= fk {
			ts.ppm = 0
		}
		ts.scroll.X = max(0, newAxis(segs, nk).x(ms)-px)
	}
	if !o.compact {
		if c.Shortcut(ui.Cmd, ui.KeyMinus) {
			zoomAt(0.8, -1)
		}
		if c.Shortcut(ui.Cmd, ui.KeyEqual) {
			zoomAt(1.25, -1)
		}
		if c.Shortcut(ui.Cmd, ui.Key0) {
			ts.ppm, ts.scroll.X = 0, 0
		}
	}

	// Ruler: the smallest step whose labels are at least tlMinPx apart.
	step := tlSteps[len(tlSteps)-1]
	for _, s := range tlSteps {
		if float64(s.Milliseconds())*kk >= tlMinPx {
			step = s
			break
		}
	}
	_, off := now.Zone()
	sameDay := func(a, b float64) bool {
		ya, ma, da := time.UnixMilli(int64(a)).Local().Date()
		yb, mb, db := time.UnixMilli(int64(b)).Local().Date()
		return ya == yb && ma == mb && da == db
	}
	ticks := ax.ticks(float64(step.Milliseconds()), float64(off)*1000, float64(tlPadR)/kk, tlMinPx, sameDay)
	label := func(tk tlTick) string {
		d := time.UnixMilli(int64(tk.ms)).Local()
		date := nui.T("{0}/{1}", int(d.Month()), d.Day())
		if step >= 24*time.Hour || (d.Hour() == 0 && d.Minute() == 0) {
			return date
		}
		if tk.dated {
			return date + " " + nui.Clock(d)
		}
		return nui.Clock(d)
	}
	breaks := ax.breaks()

	// Messages between two lanes on screen: a thin vertical line at their time.
	laneY := map[string]float32{}
	for i, r := range rows {
		if r.kind == rowLane {
			laneY[r.a.ID] = float32(i)*tlRow + tlRow/2
		}
	}
	nowX := x(nowMs)
	height := float32(len(rows)) * tlRow
	// The sticky ruler and lane heads paint over the bars that scroll under
	// them, so they are opaque: the board panel's own color (its glass over
	// the window's tint), and for the heads that with the frost of cards
	// over it, as the panels' glass (not a flat grey).
	panelBG := over(k.GlassBG, k.WindowTint.Alpha(1))
	headBG := over(k.FrostBG, panelBG)
	// On the board the range is the toolbar's (its chosen button says it):
	// the ruler's corner repeated it in grey (SPEC-界面 §11.3) and is left
	// empty there; the compact timeline has no toolbar and says its hours.
	corner := ""
	if o.compact {
		corner = nui.T("Last {0} hours", max(1, o.hours))
	}

	content := func() {
		ui.Column(c).Width(tlHead + total).Height(tlRuler + height).Children(func() {
			// The ruler, stuck to the top; its corner stuck to the left too.
			ui.Row(c).Height(tlRuler).Sticky().Top(0).ZIndex(4).Background(panelBG).
				BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
				ui.Row(c).Width(tlHead).Height(tlRuler).Shrink(0).Padding(0, 16).Sticky().Left(0).ZIndex(5).Background(headBG).
					BorderWidth(0, 1, 0, 0).BorderColor(k.Hairline).Children(func() {
					if corner != "" {
						ui.Text(c, corner).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
					}
				})
				ui.Box(c).Width(total).Height(tlRuler).Shrink(0).Children(func() {
					for _, tk := range ticks {
						tx := tk.x
						// Not under "N agents" either: the ruler's corner is
						// glass, and a label scrolled under it showed through.
						if math.Abs(float64(tx-nowX)) <= 44 || tx < ts.scroll.X {
							continue
						}
						ui.Row(c.Key(int64(tk.ms))).Absolute().Left(tx).Top(0).Bottom(0).PaddingLeft(6).Children(func() {
							ui.Box(c).Absolute().Left(0).Bottom(0).Size(1, 8).Background(k.Hairline)
							ui.Text(c, label(tk)).FontSize(nui.FSXs).TextColor(k.Text3).NoWrap()
						})
					}
					// The breaks: a mark where idle time was left out, its length in the tooltip.
					for i, bx := range breaks {
						gap := time.Duration(ax.segs[i+1].t0-ax.segs[i].t1) * time.Millisecond
						ui.Box(c.Key(fmt.Sprint("brk", i))).Absolute().Left(bx).Top(0).Size(tlBreakW, tlRuler).ZIndex(1).Background(panelBG).
							Tooltip(nui.T("{0} with no work, compressed", longElapsed(gap))).
							Draw(func(pt *ui.Painter, rc ui.Rect) { breakMark(pt, rc, k.Text3) })
					}
					kit.Fill(ui.Row(c).Attach(ui.AnchorTopLeft, ui.AnchorTop).Left(nowX).Top(6).Height(20).Padding(0, 8), k.Accent, 999).
						ZIndex(2).Children(func() {
						ui.Text(c, nui.T("now")).FontSize(nui.FSXs).FontWeight(600).TextColor(k.AccentFG).NoWrap()
					})
				})
			})
			ui.Box(c).Height(height).Children(func() {
				// Grid lines, breaks, now, and messages, under the lanes' heads.
				ui.Box(c).Absolute().Top(0).Left(tlHead).Size(total, height).PassThrough().ZIndex(-1).Draw(func(pt *ui.Painter, rc ui.Rect) {
					for _, tk := range ticks {
						tx := rc.X + tk.x
						pt.Line(tx, rc.Y, tx, rc.Y+rc.H, 1, k.Hairline.Alpha(float32(k.Hairline.A)/255*.6))
					}
					for _, bx := range breaks {
						l := rc.X + bx
						band := (&ui.Path{}).MoveTo(l, rc.Y).LineTo(l+tlBreakW, rc.Y).LineTo(l+tlBreakW, rc.Y+rc.H).LineTo(l, rc.Y+rc.H).Close()
						pt.FillPath(band, k.Hover.Alpha(float32(k.Hover.A)/255*.8))
						pt.StrokePath((&ui.Path{}).MoveTo(l+tlBreakW/2-3, rc.Y).LineTo(l+tlBreakW/2-3, rc.Y+rc.H).Dash(0, 3, 3), 1, k.Hairline)
						pt.StrokePath((&ui.Path{}).MoveTo(l+tlBreakW/2+3, rc.Y).LineTo(l+tlBreakW/2+3, rc.Y+rc.H).Dash(0, 3, 3), 1, k.Hairline)
					}
					for _, m := range w.Messages {
						y1, ok1 := laneY[m.From]
						y2, ok2 := laneY[m.To]
						if !ok1 || !ok2 || m.From == m.To {
							continue
						}
						mx := rc.X + x(float64(m.Time.UnixMilli()))
						pt.Line(mx, rc.Y+y1, mx, rc.Y+y2, 1, k.Text3)
						pt.FillPath((&ui.Path{}).Circle(mx, rc.Y+y1, 2.5), k.Text3)
						to := (&ui.Path{}).Circle(mx, rc.Y+y2, 3.5)
						pt.FillPath(to, over(k.SegOn, k.WindowTint))
						pt.StrokePath(to, 1.5, k.Text2)
					}
					pt.Line(rc.X+nowX, rc.Y, rc.X+nowX, rc.Y+rc.H, 1.5, k.Accent)
				})
				for _, r := range rows {
					switch r.kind {
					case rowSeg:
						segRow(p.App, c, r, total, headBG)
					case rowTeam:
						teamRow(c, p, r, total, headBG, from, now)
					case rowQuiet:
						quietRow(p.App, c, r, total, headBG)
					default:
						lane(c, p, r, events[r.a.ID], total, x, from, now, headBG)
					}
				}
			})
		})
	}

	ui.Box(c).Grow(1).MinHeight(0).Children(func() {
		if o.compact {
			// No scrolling of its own: the overview scrolls the page.
			box := ui.Box(c).Grow(1).MinHeight(0).Clip()
			ts.width = box.Bounds().W
			box.Children(content)
			return
		}
		sc := ui.ScrollBoth(c).Grow(1).TrackScroll(&ts.scroll).PaddingRight(nui.ScrollGutter).PaddingBottom(nui.ScrollGutter)
		sc.HandleInput(func(ev ui.InputEvent) bool {
			switch {
			case ev.Kind == ui.InputZoom:
				zoomAt(float64(ev.Scale), ev.X-tlHead)
				return true
			case ev.Kind == ui.InputScroll && ev.Mods&(ui.Ctrl|ui.Super) != 0:
				// Either key, as on the graph: a browser sends a touchpad's
				// pinch as scrolling with Control, which is Super there on a Mac.
				// a touchpad's fine steps at 0.01; a mouse notch (~100 px) by about a fifth, as on the graph
				rate := 0.0022
				if ev.Precise || math.Abs(float64(ev.DY)) < 50 {
					rate = 0.01 // a touchpad, however the browser flagged it
				}
				zoomAt(math.Exp(-float64(ev.DY)*rate), ev.X-tlHead)
				return true
			}
			return nui.ScrollSideways(&ts.scroll, ev)
		})
		ts.width = sc.Bounds().W - nui.ScrollGutter
		sc.Children(content)
		// The zoom, at the bottom right (the range is in the board's toolbar).
		nui.Glass(c, ui.Row(c).Absolute().Right(16).Bottom(16).Height(32).Padding(0, 2).Radius(nui.RBtn)).
			Background(over(k.GlassBG, k.WindowTint)).ZIndex(6).Children(func() {
			icon := func(name, tip string, fn func()) {
				b := ui.ButtonBase(c.Key(name)).MinWidth(28).Height(28).Radius(6).Padding(0, 6).TextColor(k.Text2).Label(tip).Tooltip(tip)
				if b.Hovered() {
					b.Background(k.Hover).TextColor(k.Text)
				}
				b.Children(func() { nui.Icon(c, name, 14) })
				if b.Clicked() {
					fn()
				}
			}
			icon("minus", nui.T("Zoom out (⌘−)"), func() { zoomAt(0.8, -1) })
			icon("plus", nui.T("Zoom in (⌘+)"), func() { zoomAt(1.25, -1) })
			ui.Box(c).Size(1, 16).Margin(0, 2).Background(k.Hairline)
			fit := ui.ButtonBase(c).Height(28).Radius(6).Padding(0, 8).TextColor(k.Text2).Tooltip(nui.T("Fit to window (⌘0)")).Label(nui.T("Fit"))
			if fit.Hovered() {
				fit.Background(k.Hover).TextColor(k.Text)
			}
			fit.Children(func() { ui.Text(c, nui.T("Fit")).FontSize(nui.FSSm) })
			if fit.Clicked() {
				ts.ppm, ts.scroll.X = 0, 0
			}
		})
	})
	if ts.width <= tlHead {
		c.AnimationFrame() // fit once the width is known
	}
}

// breakMark is the ruler's mark of a break: two slanted strokes.
func breakMark(pt *ui.Painter, rc ui.Rect, col ui.Color) {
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

func segRow(a *nui.App, c *ui.Context, r tlRowT, total float32, headBG ui.Color) {
	k := nui.Tok(c)
	key := "tl:" + r.key
	folded := pageStateOf(a).tlFold[key]
	// Reversed: the track is built first, so that the head paints over it.
	segBG := k.Hover.Alpha(float32(k.Hover.A) / 255 * .7)
	ui.Row(c.Key("s" + r.key)).Reverse().Height(tlRow).Background(segBG).Children(func() {
		ui.Box(c).Width(total).Height(tlRow).Shrink(0).ZIndex(-1).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline.Alpha(float32(k.Hairline.A) / 255 * .6))
		h := ui.ButtonBase(c).Width(tlHead).Height(tlRow).Shrink(0).Padding(0, 12).Gap(6).Justify(ui.Start).Sticky().Left(0).ZIndex(3).
			Background(over(segBG, headBG)).BorderWidth(0, 1, 0, 0).BorderColor(k.Hairline).Label(r.title)
		if h.Hovered() {
			h.Background(over(k.Hover, over(segBG, headBG)))
		}
		h.Children(func() {
			icon := "chevron.down"
			if folded {
				icon = "chevron.right"
			}
			nui.Icon(c, icon, 12).TextColor(k.Text2)
			nui.Icon(c, "folder", 14).TextColor(k.Text3)
			ui.Text(c, r.title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1)
			ui.Text(c, fmt.Sprint(r.n)).FontSize(nui.FSSm).TextColor(k.Text3)
		})
		if h.Clicked() {
			pageStateOf(a).tlFold[key] = !folded
		}
	})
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

// teamRow is a team's summary: its title, its time working and waiting
// for you in the range, its cost.
func teamRow(c *ui.Context, p *nui.Page, r tlRowT, total float32, headBG ui.Color, from, now time.Time) {
	k := nui.Tok(c)
	w := p.App.Workspace()
	var work, wait time.Duration
	for _, a := range client.TeamOf(w, r.key) {
		for _, sp := range client.StateSpans(a, from, now) {
			switch sp.State {
			case client.StateWorking:
				work += sp.End.Sub(sp.Start)
			case client.StateWaiting:
				wait += sp.End.Sub(sp.Start)
			}
		}
	}
	// The row says the title (and a deadline); the time worked, waited
	// and the cost are in its tooltip: a line of them under every team
	// made the column hard to read.
	parts := []string{nui.T("Worked {0}", elapsed(work))}
	// Its deadline (a plan event bound to it: the new-task menu's
	// 截止时间), first: the ruler ends at now, the deadline lies ahead.
	due, hasDue := client.DeadlineOf(w, r.key)
	if hasDue {
		parts = append([]string{nui.T("Due {0}", nui.RunTime(due.DeadlineAt, !sameWeek(due.DeadlineAt, now)))}, parts...)
	}
	if wait > 0 {
		parts = append(parts, nui.T("waited for you {0}", elapsed(wait)))
	}
	if r.sum.CostUSD > 0 {
		parts = append(parts, nui.Money(r.sum.CostUSD))
	}
	line := strings.Join(parts, " · ")
	title := r.sum.Task.Title
	dueText := ""
	if hasDue {
		dueText = nui.T("Due {0}", nui.RunTime(due.DeadlineAt, !sameWeek(due.DeadlineAt, now)))
	}
	ui.Row(c.Key("t" + r.key)).Reverse().Height(tlRow).Children(func() {
		ui.Box(c).Width(total).Height(tlRow).Shrink(0).ZIndex(-1).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline.Alpha(float32(k.Hairline.A) / 255 * .6))
		h := ui.ButtonBase(c).Width(tlHead).Height(tlRow).Shrink(0).Padding(0, 12, 0, 16).Gap(6).Justify(ui.Start).Sticky().Left(0).ZIndex(3).
			Background(headBG).BorderWidth(0, 1, 0, 0).BorderColor(k.Hairline).Label(title).Tooltip(title + "\n" + line)
		if h.Hovered() {
			h.Background(over(k.Hover, headBG))
		}
		h.Children(func() {
			ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text2).SingleLine().Shrink(1).MinWidth(0)
			if dueText != "" {
				dt := ui.Text(c, dueText).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Shrink(0)
				if due.DeadlineAt.Before(now.Add(2 * time.Hour)) {
					dt.TextColor(k.OrangeFG) // due soon, or past it
				}
			}
		})
		if h.Clicked() && r.sum.Lead != "" {
			nui.OpenAgentID(p.App, r.sum.Lead, nui.CmdClick(h))
		}
	})
}

// sameWeek says whether t is within six days of now (a weekday names it).
func sameWeek(t, now time.Time) bool {
	d := t.Sub(now)
	return d > -24*time.Hour && d < 6*24*time.Hour
}

// quietRow folds a team's agents with nothing in the range.
func quietRow(a *nui.App, c *ui.Context, r tlRowT, total float32, headBG ui.Color) {
	k := nui.Tok(c)
	open := pageStateOf(a).tlFold["quiet:"+r.key]
	label := nui.T("{0} with no activity in this range", nui.AgentsText(r.n))
	if open {
		label = nui.T("Fold the agents with no activity")
	}
	ui.Row(c.Key("q" + r.key)).Reverse().Height(tlRow).Children(func() {
		ui.Box(c).Width(total).Height(tlRow).Shrink(0).ZIndex(-1).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline.Alpha(float32(k.Hairline.A) / 255 * .6))
		h := ui.ButtonBase(c).Width(tlHead).Height(tlRow).Shrink(0).Padding(0, 12, 0, 32).Gap(6).Justify(ui.Start).Sticky().Left(0).ZIndex(3).
			Background(headBG).BorderWidth(0, 1, 0, 0).BorderColor(k.Hairline).Label(label)
		if h.Hovered() {
			h.Background(over(k.Hover, headBG))
		}
		h.Children(func() {
			icon := "chevron.right"
			if open {
				icon = "chevron.down"
			}
			nui.Icon(c, icon, 10).TextColor(k.Text3)
			ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Shrink(1)
		})
		if h.Clicked() {
			pageStateOf(a).tlFold["quiet:"+r.key] = !open
		}
	})
}

// eventLook is a mark's color and words.
func eventLook(k *nui.Tokens, kind string) (ui.Color, string) {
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

// lane is one agent's row: its head (stuck to the left), its states and
// its marks.
func lane(c *ui.Context, p *nui.Page, r tlRowT, evs []client.TimelineEvent, total float32, x func(float64) float32, from, now time.Time, headBG ui.Color) {
	k := nui.Tok(c)
	a := r.a
	ms := func(t time.Time) float64 { return float64(t.UnixMilli()) }
	glow := nui.VendorColor(a.Icon, k.Accent)
	row := ui.Row(c.Key(a.ID)).Reverse().Height(tlRow) // the head paints over the track
	if a.Offline {
		row.Tooltip(nui.T("Its machine is offline"))
	}
	row.Children(func() {
		ui.Box(c).Width(total).Height(tlRow).Shrink(0).ZIndex(-1).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline.Alpha(float32(k.Hairline.A) / 255 * .6)).Children(func() {
			for i, s := range client.StateSpans(a, from, now) {
				l, rr := x(ms(s.Start)), x(ms(s.End))
				wpx := max(tlMinBar, rr-l)
				tip := s.Label
				if tip != "" {
					tip += "\n"
				}
				tip += stateWord(s.State) + " · " + nui.Clock(s.Start) + "–" + nui.Clock(s.End) + " (" + elapsed(s.End.Sub(s.Start)) + ")"
				switch s.State {
				case client.StateIdle:
					kit.Fill(ui.Box(c.Key(i)).Absolute().Left(l).Top(tlRow/2-1).Size(wpx, 2), k.Text3.Alpha(.35), 1).Tooltip(tip)
					continue
				case client.StateAsleep:
					continue
				}
				bar := ui.Row(c.Key(i)).Absolute().Left(l).Top(8).Size(wpx, 16).Radius(8).Padding(0, 8).Clip().Tooltip(tip)
				if s.State == client.StateWaiting {
					bar.Background(k.Orange)
				} else {
					bar.Background(glow)
				}
				if a.Offline {
					bar.Opacity(.5).Background(k.Gray)
				}
				if wpx >= 56 && s.Label != "" {
					bar.Children(func() {
						ui.Text(c, nui.ShortPaths(s.Label)).FontSize(nui.FSXs).TextColor(k.AccentFG).SingleLine().MinWidth(0)
					})
				}
			}
			for i, e := range evs {
				col, word := eventLook(k, e.Kind)
				tip := nui.T(word) + " · " + nui.Clock(e.T)
				if e.Text != "" {
					tip += "\n" + e.Text
				}
				m := kit.Fill(ui.ButtonBase(c.Key("e"+fmt.Sprint(i))).Absolute().Left(x(ms(e.T))-5).Top(2).Size(10, 10), col, 5).Border(1.5, headBG).ZIndex(2).Label(nui.T(word)).Tooltip(tip)
				if m.Clicked() {
					nui.OpenAgentID(p.App, e.AgentID, nui.CmdClick(m))
				}
			}
		})
		d := depth(a)
		name := rowName(p.App.Workspace(), a)
		tip := name
		if st := client.StepOf(a); st != "" {
			tip += "\n" + st
		}
		h := ui.ButtonBase(c).Width(tlHead).Height(tlRow).Shrink(0).Gap(8).Padding(0, 12, 0, float32(16+16*d)).Justify(ui.Start).
			Sticky().Left(0).ZIndex(3).Background(headBG).BorderWidth(0, 1, 0, 0).BorderColor(k.Hairline).Label(name).Tooltip(tip)
		if h.Hovered() {
			h.Background(over(k.Hover, headBG))
		}
		if a.Role != client.RoleSubagent {
			h.PopoverMenu(p.App.NodeMenu(nui.NodeOfAgent(p.App.Workspace(), a)), nui.ContextLook(c)) // right-click: the sidebar's menu, with its Delete…
		}
		h.Children(func() {
			m := nui.Mark(c, a.Icon, a.ProgramName, 20)
			if a.Offline {
				m.Opacity(.6)
			}
			t := ui.Text(c, nui.ClipName(name)).SingleLine().Grow(1).MinWidth(0)
			// One size for every row; the lead a little bolder, the
			// indent says the rest.
			t.FontSize(nui.FSSm).TextColor(k.Text)
			if d == 0 {
				t.FontWeight(600)
			}
			if r.ended > 0 {
				nui.Faint(c, fmt.Sprintf("+%d", r.ended)).Tooltip(nui.SubAgents(r.ended))
			}
			if a.Offline {
				nui.Dot(c, k.Gray, 7)
			} else {
				p.App.AgentMark(c, a, 7)
			}
		})
		if h.Clicked() {
			nui.OpenAgent(p.App, a, nui.CmdClick(h))
		}
	})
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

// over composites top over base, both translucent (Color.Over keeps the
// base's alpha): the panels' layered backgrounds of canvas.css.
func over(top, base ui.Color) ui.Color {
	ta, ba := float32(top.A)/255, float32(base.A)/255
	a := ta + ba*(1-ta)
	if a <= 0 {
		return ui.Transparent
	}
	o := top.Mix(base, 1-ta/a)
	o.A = uint8(a*255 + .5)
	return o
}

// rowName is a timeline row's name: a team's lead goes by its team's
// title, not "Lead" (every row of a real board read "主控").
func rowName(w *client.Workspace, a client.Agent) string {
	name := graph.CardName(a)
	if a.Role != client.RoleLead || !strings.EqualFold(name, nui.T("Lead")) || w == nil {
		return name
	}
	for _, t := range w.Tasks {
		if t.ID == a.TaskID && t.Title != "" {
			return t.Title
		}
	}
	return name
}
