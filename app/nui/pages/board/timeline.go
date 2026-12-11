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
// is the last 2 hours by default, Today or This week; agents with nothing
// in the range fold into one line per team, and sub-agents whose work is
// over into their parent's row. Team messages are thin vertical lines
// between lanes. Every row is the same height.

const (
	tlRow   = 32
	tlHead  = 216
	tlRuler = 32
	tlMinPx = 72
	tlPadR  = 64 // room after "now"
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
	rng    string // "" (the last 2 hours) | "today" | "week"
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

// tlFrom is where the range starts.
func tlFrom(rng string, now time.Time) time.Time {
	switch rng {
	case "today":
		y, m, d := now.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	case "week":
		return now.Add(-7 * 24 * time.Hour)
	}
	return now.Add(-2 * time.Hour)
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

func timeline(c *ui.Context, p *nui.Page, w *client.Workspace, agents []client.Agent) {
	k := nui.Tok(c)
	ts := &pageStateOf(p.App).st.tl
	now := time.Now()
	fold := pageStateOf(p.App).tlFold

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
	from := tlFrom(ts.rng, now)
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
				if pageStateOf(p.App).tlFold["quiet:"+task] {
					for _, a := range quiet {
						rows = append(rows, tlRowT{kind: rowLane, a: a, ended: ended[a.ID]})
					}
				}
				rows = append(rows, tlRowT{kind: rowQuiet, key: task, n: len(quiet)})
			}
		}
	}

	// The time range: the earliest start in view (at most a week back) to now.
	nowMs := float64(now.UnixMilli())
	t0 := float64(from.UnixMilli())
	t1 := nowMs

	width := ts.width
	if width <= tlHead {
		winW, _ := c.Size()
		width = winW - nui.NavW - nui.AsideW - 60
	}
	fitK := float64(width-tlHead-tlPadR) / (t1 - t0)
	// First view: the whole range fits.
	if ts.ppm == 0 && ts.width > tlHead {
		ts.ppm, ts.scroll.X = fitK, 0
	}
	kk := ts.ppm
	if kk == 0 {
		kk = fitK
	}
	total := float32(math.Max(float64(width-tlHead), (t1-t0)*kk+tlPadR))
	x := func(ms float64) float32 { return float32((ms - t0) * kk) }

	zoomAt := func(f float64, px float32) {
		if px < 0 {
			px = (width - tlHead) / 2
		}
		// From the zoom as it is now, not as this frame began: a pinch
		// sends several small steps a frame, and each builds on the last.
		cur := ts.ppm
		if cur == 0 {
			cur = kk
		}
		ms := t0 + float64(ts.scroll.X+px)/cur
		nk := math.Min(math.Max(cur*f, fitK), 2.0/1000)
		ts.ppm = nk
		ts.scroll.X = float32((ms-t0)*nk) - px
	}
	if c.Shortcut(ui.Cmd, ui.KeyMinus) {
		zoomAt(0.8, -1)
	}
	if c.Shortcut(ui.Cmd, ui.KeyEqual) {
		zoomAt(1.25, -1)
	}
	if c.Shortcut(ui.Cmd, ui.Key0) {
		ts.ppm, ts.scroll.X = fitK, 0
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
	offMs := float64(off) * 1000
	stepMs := float64(step.Milliseconds())
	var ticks []float64
	for tk := math.Ceil((t0+offMs)/stepMs)*stepMs - offMs; tk <= t1+tlPadR/kk; tk += stepMs {
		ticks = append(ticks, tk)
	}
	label := func(ms float64) string {
		d := time.UnixMilli(int64(ms)).Local()
		if step >= 24*time.Hour || (d.Hour() == 0 && d.Minute() == 0) {
			return nui.T("{0}/{1}", int(d.Month()), d.Day())
		}
		return nui.Clock(d)
	}

	// Messages between two lanes on screen: a thin vertical line at their time.
	laneY := map[string]float32{}
	for i, r := range rows {
		if r.kind == rowLane {
			laneY[r.a.ID] = float32(i)*tlRow + tlRow/2
		}
	}
	events := map[string][]client.TimelineEvent{}
	for _, e := range client.TimelineEvents(w, from) {
		events[e.AgentID] = append(events[e.AgentID], e)
	}
	nowX := x(nowMs)
	height := float32(len(rows)) * tlRow
	// The sticky ruler and lane heads paint over the bars that scroll under
	// them, so they are opaque: the board panel's own color (its glass over
	// the window's tint), and for the heads that with the frost of cards
	// over it, as the panels' glass (not a flat grey).
	panelBG := over(k.GlassBG, k.WindowTint.Alpha(1))
	headBG := over(k.FrostBG, panelBG)

	ui.Box(c).Grow(1).MinHeight(0).Children(func() {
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
		sc.Children(func() {
			ui.Column(c).Width(tlHead + total).Height(tlRuler + height).Children(func() {
				// The ruler, stuck to the top; its corner stuck to the left too.
				ui.Row(c).Height(tlRuler).Sticky().Top(0).ZIndex(4).Background(panelBG).
					BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
					ui.Row(c).Width(tlHead).Height(tlRuler).Shrink(0).Padding(0, 16).Sticky().Left(0).ZIndex(5).Background(headBG).
						BorderWidth(0, 1, 0, 0).BorderColor(k.Hairline).Children(func() {
						ui.Text(c, rangeWord(ts.rng)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
					})
					ui.Box(c).Width(total).Height(tlRuler).Shrink(0).Children(func() {
						for _, tk := range ticks {
							tx := x(tk)
							// Not under "N agents" either: the ruler's corner is
							// glass, and a label scrolled under it showed through.
							if math.Abs(float64(tx-nowX)) <= 56 || tx < ts.scroll.X {
								continue
							}
							ui.Row(c.Key(int64(tk))).Absolute().Left(tx).Top(0).Bottom(0).PaddingLeft(6).Children(func() {
								ui.Box(c).Absolute().Left(0).Bottom(0).Size(1, 8).Background(k.Hairline)
								ui.Text(c, label(tk)).FontSize(nui.FSXs).TextColor(k.Text3).NoWrap()
							})
						}
						ui.Row(c).Attach(ui.AnchorTopLeft, ui.AnchorTop).Left(nowX).Top(6).Height(20).Padding(0, 8).Radius(999).Background(k.Accent).
							Children(func() {
								ui.Text(c, nui.T("now")).FontSize(nui.FSXs).FontWeight(600).TextColor(k.AccentFG).NoWrap()
							})
					})
				})
				ui.Box(c).Height(height).Children(func() {
					// Grid lines, now, and messages, under the lanes' heads.
					ui.Box(c).Absolute().Top(0).Left(tlHead).Size(total, height).PassThrough().ZIndex(-1).Draw(func(pt *ui.Painter, rc ui.Rect) {
						for _, tk := range ticks {
							tx := rc.X + x(tk)
							pt.Line(tx, rc.Y, tx, rc.Y+rc.H, 1, k.Hairline.Alpha(float32(k.Hairline.A)/255*.6))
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
		})
		// The zoom, at the bottom right.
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
			for _, r := range []struct{ id, label string }{{"", "2 hours"}, {"today", "Today"}, {"week", "This week"}} {
				on := ts.rng == r.id
				b := ui.ButtonBase(c.Key("rng"+r.id)).Height(28).Radius(6).Padding(0, 8).TextColor(k.Text2).Label(nui.T(r.label))
				if on {
					b.Background(k.SegOn).TextColor(k.Text)
				} else if b.Hovered() {
					b.Background(k.Hover).TextColor(k.Text)
				}
				b.Children(func() {
					t := ui.Text(c, nui.T(r.label)).FontSize(nui.FSSm)
					if on {
						t.FontWeight(600)
					}
				})
				if b.Clicked() && !on {
					ts.rng, ts.ppm, ts.scroll.X = r.id, 0, 0
				}
			}
			ui.Box(c).Size(1, 16).Margin(0, 2).Background(k.Hairline)
			icon("minus", nui.T("Zoom out (⌘−)"), func() { zoomAt(0.8, -1) })
			icon("plus", nui.T("Zoom in (⌘+)"), func() { zoomAt(1.25, -1) })
			ui.Box(c).Size(1, 16).Margin(0, 2).Background(k.Hairline)
			fit := ui.ButtonBase(c).Height(28).Radius(6).Padding(0, 8).TextColor(k.Text2).Tooltip(nui.T("Fit to window (⌘0)")).Label(nui.T("Fit"))
			if fit.Hovered() {
				fit.Background(k.Hover).TextColor(k.Text)
			}
			fit.Children(func() { ui.Text(c, nui.T("Fit")).FontSize(nui.FSSm) })
			if fit.Clicked() {
				ts.ppm, ts.scroll.X = fitK, 0
			}
		})
	})
	if ts.ppm == 0 && ts.width > tlHead {
		c.AnimationFrame() // fit once the width is known
	}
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

// rangeWord names the range in the ruler's corner.
func rangeWord(rng string) string {
	switch rng {
	case "today":
		return nui.T("Today")
	case "week":
		return nui.T("This week")
	}
	return nui.T("Last 2 hours")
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
	parts := []string{nui.T("Worked {0}", elapsed(work))}
	if wait > 0 {
		parts = append(parts, nui.T("waited for you {0}", elapsed(wait)))
	}
	if r.sum.CostUSD > 0 {
		parts = append(parts, nui.Money(r.sum.CostUSD))
	}
	line := strings.Join(parts, " · ")
	title := r.sum.Task.Title
	ui.Row(c.Key("t" + r.key)).Reverse().Height(tlRow).Children(func() {
		ui.Box(c).Width(total).Height(tlRow).Shrink(0).ZIndex(-1).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline.Alpha(float32(k.Hairline.A) / 255 * .6))
		h := ui.ButtonBase(c).Width(tlHead).Height(tlRow).Shrink(0).Padding(0, 12, 0, 16).Gap(6).Justify(ui.Start).Sticky().Left(0).ZIndex(3).
			Background(headBG).BorderWidth(0, 1, 0, 0).BorderColor(k.Hairline).Label(title).Tooltip(title + "\n" + line)
		if h.Hovered() {
			h.Background(over(k.Hover, headBG))
		}
		h.Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, title).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text2).SingleLine()
				ui.Text(c, line).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine()
			})
		})
		if h.Clicked() && r.sum.Lead != "" {
			p.Go("/session/" + r.sum.Lead)
		}
	})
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
			ui.Text(c, label).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine().Shrink(1)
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
				wpx := max(3, rr-l)
				tip := s.Label
				if tip != "" {
					tip += "\n"
				}
				tip += stateWord(s.State) + " · " + nui.Clock(s.Start) + "–" + nui.Clock(s.End) + " (" + elapsed(s.End.Sub(s.Start)) + ")"
				switch s.State {
				case client.StateIdle:
					ui.Box(c.Key(i)).Absolute().Left(l).Top(tlRow/2-1).Size(wpx, 2).Radius(1).Background(k.Text3.Alpha(.35)).Tooltip(tip)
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
				m := ui.ButtonBase(c.Key("e"+fmt.Sprint(i))).Absolute().Left(x(ms(e.T))-5).Top(2).Size(10, 10).Radius(5).
					Background(col).Border(1.5, headBG).ZIndex(2).Label(nui.T(word)).Tooltip(tip)
				if m.Clicked() {
					p.Go("/session/" + e.AgentID)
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
			switch d {
			case 0:
				t.FontSize(nui.FS).FontWeight(600).TextColor(k.Text)
			case 1:
				t.FontSize(nui.FS).TextColor(k.Text)
			default:
				t.FontSize(nui.FSSm).TextColor(k.Text2)
			}
			if r.ended > 0 {
				nui.Faint(c, fmt.Sprintf("+%d", r.ended)).Tooltip(nui.SubAgents(r.ended))
			}
			col := nui.StatusColor(c, a.Status)
			if a.Offline {
				col = k.Gray
			}
			nui.Dot(c, col, 7)
		})
		if h.Clicked() {
			id := a.ID
			if a.Role == client.RoleSubagent && a.ParentID != "" {
				id = a.ParentID
			}
			p.Go("/session/" + id)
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
