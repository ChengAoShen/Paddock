package board

import (
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/graph"
)

// What the timeline shows, worked out from the workspace: its rows and its
// times (timeline.go draws them, tlaxis.go lays the times out).

// Timeline row kinds.
const (
	rowLane  = iota // an agent
	rowSeg          // a project's head
	rowTeam         // a team's summary
	rowQuiet        // a team's agents with nothing in the range, folded
)

// tlRowT is a row: its kind and whose it is (an agent, a project, a team).
type tlRowT struct {
	kind  int
	key   string
	title string
	n     int
	ended int // its program's sub-agents that are over, folded into it
}

// tlData is the timeline at one moment.
type tlData struct {
	w         *client.Workspace
	now, from time.Time
	agents    map[string]client.Agent
	rows      []tlRowT
	events    map[string][]client.TimelineEvent
	segs      [][2]float64 // the stretches with work (tlSegments)
}

func ms(t time.Time) float64 { return float64(t.UnixMilli()) }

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

// tlRows are the rows: the agents come sorted; a project and a tree take
// the place of their first agent.
func tlRows(w *client.Workspace, agents []client.Agent, fold map[string]bool, from, now time.Time) []tlRowT {
	projOf, name := map[string]string{}, map[string]string{"": "—"}
	for _, t := range w.Tasks {
		projOf[t.ID] = t.ProjectID
	}
	for _, pr := range w.Projects {
		name[pr.ID] = pr.Name
	}
	at, order := map[string]int{}, map[string]int{}
	var projects []string
	for i, a := range agents {
		at[a.ID] = i
		if _, ok := order[a.TaskID]; !ok {
			order[a.TaskID] = len(order)
		}
		if pid := projOf[a.TaskID]; !slices.Contains(projects, pid) {
			projects = append(projects, pid)
		}
	}
	// Sub-agents whose work is over fold into their parent's row.
	ended := map[string]int{}
	for _, a := range slices.Concat(w.EndedSubs, agents) {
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
		title, ok := name[pid]
		if !ok {
			title = pid
		}
		rows = append(rows, tlRowT{kind: rowSeg, key: pid, title: title, n: len(lanes)})
		if fold["tl:"+pid] {
			continue
		}
		lane := func(as []client.Agent) {
			for _, a := range as {
				rows = append(rows, tlRowT{kind: rowLane, key: a.ID, ended: ended[a.ID]})
			}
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
			rows = append(rows, tlRowT{kind: rowTeam, key: task})
			lane(active)
			if len(quiet) > 0 {
				if fold["quiet:"+task] {
					lane(quiet)
				}
				rows = append(rows, tlRowT{kind: rowQuiet, key: task, n: len(quiet)})
			}
		}
	}
	return rows
}

// atWork leaves of rows the teams with work in the range and their agents
// at work: the compact timeline's.
func atWork(rows []tlRowT) []tlRowT {
	var kept []tlRowT
	for i, r := range rows {
		if r.kind == rowLane || r.kind == rowTeam && i+1 < len(rows) && rows[i+1].kind == rowLane {
			kept = append(kept, r)
		}
	}
	return kept
}

func tlDataOf(w *client.Workspace, agents []client.Agent, rng string, fold map[string]bool, o tlOpts) *tlData {
	now := time.Now()
	d := &tlData{w: w, now: now, from: tlRange(rng, agents, now), agents: map[string]client.Agent{}, events: map[string][]client.TimelineEvent{}}
	if o.compact {
		d.from = now.Add(-time.Duration(max(1, o.hours)) * time.Hour)
	}
	for _, a := range agents {
		d.agents[a.ID] = a
	}
	d.rows = tlRows(w, agents, fold, d.from, now)
	if o.compact {
		d.rows = atWork(d.rows)
	}
	evs := client.TimelineEvents(w, d.from)
	for _, e := range evs {
		d.events[e.AgentID] = append(d.events[e.AgentID], e)
	}
	d.segs = tlSegments(tlActs(agents, evs, d.from, now), ms(d.from), ms(now))
	return d
}

// teamLineVM is what a team's row says: its title and deadline; the time
// worked, waited and the cost are in its tooltip: a line of them under
// every team made the column hard to read.
type teamLineVM struct {
	title, lead, due, tip string
	soon                  bool // due soon, or past it
}

func (d *tlData) team(id string) teamLineVM {
	var work, wait time.Duration
	for _, a := range client.TeamOf(d.w, id) {
		for _, sp := range client.StateSpans(a, d.from, d.now) {
			switch sp.State {
			case client.StateWorking:
				work += sp.End.Sub(sp.Start)
			case client.StateWaiting:
				wait += sp.End.Sub(sp.Start)
			}
		}
	}
	var v teamLineVM
	var parts []string
	// Its deadline (a plan event bound to it: the new-task menu's
	// 截止时间), first: the ruler ends at now, the deadline lies ahead.
	if due, ok := client.DeadlineOf(d.w, id); ok {
		v.due = nui.T("Due {0}", nui.RunTime(due.DeadlineAt, !sameWeek(due.DeadlineAt, d.now)))
		v.soon = due.DeadlineAt.Before(d.now.Add(2 * time.Hour))
		parts = append(parts, v.due)
	}
	parts = append(parts, nui.T("Worked {0}", elapsed(work)))
	if wait > 0 {
		parts = append(parts, nui.T("waited for you {0}", elapsed(wait)))
	}
	for _, t := range d.w.Tasks {
		if t.ID == id {
			s := client.Summarize(d.w, t, d.now)
			v.title, v.lead = t.Title, s.Lead
			if s.CostUSD > 0 {
				parts = append(parts, nui.Money(s.CostUSD))
			}
		}
	}
	v.tip = v.title + "\n" + strings.Join(parts, " · ")
	return v
}

// barVM is a stretch of an agent's lane; end 0 is now.
type barVM struct {
	start, end   float64
	state, label string
}

func (d *tlData) bars(id string) []barVM {
	var out []barVM
	for _, sp := range client.StateSpans(d.agents[id], d.from, d.now) {
		if sp.State == client.StateAsleep {
			continue
		}
		b := barVM{start: ms(sp.Start), end: ms(sp.End), state: sp.State, label: sp.Label}
		if !sp.End.Before(d.now) {
			b.end = 0
		}
		out = append(out, b)
	}
	return out
}

// laneVM is an agent's lane's head.
type laneVM struct {
	name, icon, program, tip string
	depth                    int
	offline, menu            bool
	mark                     nui.StateKind
}

func (d *tlData) lane(a *nui.App, id string) laneVM {
	ag := d.agents[id]
	v := laneVM{name: rowName(d.w, ag), icon: ag.Icon, program: ag.ProgramName, depth: depth(ag), offline: ag.Offline, menu: ag.Role != client.RoleSubagent, mark: a.MarkOf(ag)}
	v.tip = v.name
	if st := client.StepOf(ag); st != "" {
		v.tip += "\n" + st
	}
	return v
}

// tlScale is the timeline laid out in a width.
type tlScale struct {
	tlAxis
	fit    float64 // the scale the whole range fits at
	total  float32 // the time area's width
	now    float32
	step   time.Duration // between the ruler's marks
	marks  []tlTick
	height float32 // the rows'
}

func (d *tlData) scale(ppm float64, width float32) tlScale {
	s := tlScale{fit: fitK(d.segs, width-tlHead-tlPadR), height: float32(len(d.rows)) * tlRow}
	// ppm 0 is fitted: the whole range in view at any width, as now moves.
	s.tlAxis = newAxis(d.segs, max(ppm, s.fit))
	s.total = max(width-tlHead, s.width()+tlPadR)
	s.now = s.x(ms(d.now))
	// Ruler: the smallest step whose labels are at least tlMinPx apart.
	for _, m := range []int{1, 2, 5, 10, 15, 30, 60, 120, 180, 360, 720, 1440, 2880, 10080} {
		s.step = time.Duration(m) * time.Minute
		if float64(s.step.Milliseconds())*s.k >= tlMinPx {
			break
		}
	}
	_, off := d.now.Zone()
	sameDay := func(a, b float64) bool {
		ya, ma, da := time.UnixMilli(int64(a)).Local().Date()
		yb, mb, db := time.UnixMilli(int64(b)).Local().Date()
		return ya == yb && ma == mb && da == db
	}
	s.marks = s.ticks(float64(s.step.Milliseconds()), float64(off)*1000, float64(tlPadR)/s.k, tlMinPx, sameDay)
	// None under "now".
	s.marks = slices.DeleteFunc(s.marks, func(tk tlTick) bool { return math.Abs(float64(tk.x-s.now)) <= 44 })
	return s
}

// label is a mark's time, with its date where the day changes.
func (s tlScale) label(tk tlTick) string {
	d := time.UnixMilli(int64(tk.ms)).Local()
	date := nui.T("{0}/{1}", int(d.Month()), d.Day())
	switch {
	case s.step >= 24*time.Hour || d.Hour() == 0 && d.Minute() == 0:
		return date
	case tk.dated:
		return date + " " + nui.Clock(d)
	}
	return nui.Clock(d)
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
