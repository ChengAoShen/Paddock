package board

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The organization widget on the Overview (SPEC §2.1): a project filter
// (all, or one project) in its head; with all, projects → their tasks;
// with one, each task's lead → its members (wide, with what each does).
// Drag pans, Ctrl/⌘ + wheel or a pinch zooms (a plain wheel scrolls the
// page under it), the corner has −, fit and +. A member or task opens its
// conversation; a project's right click is the project's menu (its
// memory too); a project's click shows that project alone.

// orgSideways says whether a finger's move goes mostly sideways.
func orgSideways(dx, dy float32) bool {
	return math.Abs(float64(dx)) > 1.5*math.Abs(float64(dy))
}

func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "org", Name: func() string { return nui.T("Organization") },
		Icon: "account_tree", Color: s.Hex("#5856d6"), Page: "/board?view=graph",
		Sizes: [][2]int{{1, 1}, {2, 2}, {2, 3}, {4, 3}, {4, 4}},
		Extra: orgFilter,
		Draw:  orgWidget,
	})
}

// orgAll is the filter's value for every project.
const orgAll = "*"

// orgState is the widget's filter and view, kept while the app runs.
type orgState struct {
	project *ui.Signal[string] // orgAll, a project id, or "" for the busiest
	view    *ui.Signal[orgPan]
}

// orgPan is the pan and the zoom; the zero one is fitted to the card.
type orgPan struct{ tx, ty, k float32 }

func orgStateOf(a *nui.App) *orgState {
	return nui.StateOf(a, "board.overview.org", func() *orgState { return &orgState{ui.NewSignal(""), ui.NewSignal(orgPan{})} })
}

// show filters by project, fitted again.
func (st *orgState) show(project string) {
	st.project.Set(project)
	st.view.Set(orgPan{})
}

// members are a task's team members: no sub-agent, advisor or secretary.
func members(w *client.Workspace, taskID string) []client.Agent {
	var out []client.Agent
	for _, a := range client.TeamOf(w, taskID) {
		if a.Role != client.RoleSubagent && a.Role != client.RoleAdvisor && a.Role != client.RoleSecretary {
			out = append(out, a)
		}
	}
	return out
}

// busiestProject is the project with the most that needs the person,
// then the most agents at work (the first on a tie); "" when no project
// has a member.
func busiestProject(w *client.Workspace) string {
	score := map[string]int{}
	has := map[string]bool{}
	for _, t := range w.Tasks {
		for _, a := range members(w, t.ID) {
			has[t.ProjectID] = true
			if client.Active(a.State) {
				score[t.ProjectID]++
			}
		}
	}
	for _, it := range w.Attention {
		pid := it.ProjectID
		if pid == "" {
			for _, t := range w.Tasks {
				if t.ID == it.TaskID {
					pid = t.ProjectID
				}
			}
		}
		score[pid] += 100
	}
	best := ""
	for _, p := range w.Projects {
		if has[p.ID] && (best == "" || score[p.ID] > score[best]) {
			best = p.ID
		}
	}
	return best
}

// orgProject is the filter as shown: the chosen project, or the busiest.
func orgProject(st *orgState, w *client.Workspace) string {
	id := st.project.Get()
	if id == orgAll || slices.ContainsFunc(w.Projects, func(p client.Project) bool { return p.ID == id }) {
		return id
	}
	return cmp.Or(busiestProject(w), orgAll)
}

func orgFilter(p *nui.Page, _ *client.Workspace, ww, hh int) {
	if ww == 1 && hh == 1 {
		return
	}
	st := orgStateOf(p.App)
	opts := nui.PickList(p, func(w *client.Workspace) []nui.Option {
		opts := nui.Opts(orgAll, nui.T("All projects"))
		for _, pr := range w.Projects {
			opts = append(opts, nui.Option{Value: pr.ID, Label: cmp.Or(pr.Name, pr.ID)})
		}
		return opts
	})
	nui.Dropdown(nui.Pick(p, func(w *client.Workspace) string { return orgProject(st, w) }), opts, nui.DropdownOpts{Small: true, Icon: "filter_list"}, st.show)
}

// orgNode is a node of the diagram: a project, a task, a lead or a member;
// where it is, and what it says.
type orgNode struct {
	key, id         string // id: the project's, or the agent's a click opens
	kind            byte   // 'p', 't', 'l' or 'm'
	x, y, w, h      float32
	icon, who, name string
	line            string // what it does, or how many members
	waits           int
	mark            nui.StateKind
}

// orgLink is a curve from one node's right to another's left.
type orgLink struct {
	x0, y0, x1, y1 float32
	warn           bool
}

// orgChart is the diagram laid out in W × H (its height grows with it).
type orgChart struct {
	nodes []orgNode
	links []orgLink
	h     float32
}

func orgAgent(p *nui.Page, a client.Agent, kind byte) orgNode {
	return orgNode{id: a.ID, kind: kind, icon: a.Icon, who: a.Name, name: a.Name, line: cmp.Or(client.StepOf(a), a.Activity, a.TaskDesc), mark: p.App.MarkOf(a)}
}

func (n orgNode) at(key string, x, y, w, h float32) orgNode {
	n.key, n.x, n.y, n.w, n.h = key, x, y, w, h
	return n
}

// orgTeams are the projects, each with its tasks.
func orgTeams(p *nui.Page, w *client.Workspace, W, H float32) (c orgChart) {
	type row struct {
		p client.Project
		t client.Task
	}
	var rows []row
	for _, pr := range w.Projects {
		for _, t := range w.Tasks {
			if t.ProjectID == pr.ID && len(members(w, t.ID)) > 0 {
				rows = append(rows, row{pr, t})
			}
		}
	}
	const rh = 38
	c.h = max(H, float32(len(rows))*rh)
	off := (c.h - float32(len(rows))*rh) / 2
	lw := min(120, W*.3)
	kx := lw + 36
	kw := max(170, W-kx)
	for i := 0; i < len(rows); {
		pr, from := rows[i].p, i
		for i < len(rows) && rows[i].p.ID == pr.ID {
			i++
		}
		mid := func(i int) float32 { return off + float32(i)*rh + rh/2 }
		y := (mid(from) + mid(i-1)) / 2
		c.nodes = append(c.nodes, orgNode{id: pr.ID, kind: 'p', name: cmp.Or(pr.Name, pr.ID)}.at("p:"+pr.ID, 0, y-17, lw, 34))
		for j := from; j < i; j++ {
			t := rows[j].t
			c.links = append(c.links, orgLink{lw, y, kx, mid(j), false})
			team := members(w, t.ID)
			lead, waits := team[0], 0
			for _, a := range team {
				if a.ID == t.Lead {
					lead = a
				}
				if a.Shown() == client.StatusWaiting {
					waits++
				}
			}
			n := orgAgent(p, lead, 't')
			n.name, n.line, n.waits = nui.TeamName(w, t.ID), "", waits
			if len(team) > 1 {
				n.line = nui.T("{0} members", len(team))
			}
			c.nodes = append(c.nodes, n.at("t:"+t.ID, kx, mid(j)-15, kw, 30))
		}
	}
	return c
}

// orgTeam are one project's leads, each with its members.
func orgTeam(p *nui.Page, w *client.Workspace, project string, W, H float32) (c orgChart) {
	type group struct {
		lead client.Agent
		kids []client.Agent
	}
	var groups []group
	n := 0
	for _, t := range nui.SortTasks(w) {
		team := members(w, t.ID)
		if t.ProjectID != project || len(team) == 0 {
			continue
		}
		i := max(0, slices.IndexFunc(team, func(a client.Agent) bool { return a.ID == t.Lead || t.Lead == "" && a.Role == client.RoleLead }))
		g := group{team[i], slices.Delete(slices.Clone(team), i, i+1)}
		groups = append(groups, g)
		n += max(1, len(g.kids))
	}
	if n == 0 {
		return c
	}
	aps := nui.ApprovalsOf(w)
	gaps := float32(len(groups)-1) * 10
	rh := max(36, min(48, H/float32(n)))
	c.h = max(H, float32(n)*rh+gaps)
	y0 := (c.h - float32(n)*rh - gaps) / 2
	lw := min(150, W*.36)
	kx := lw + 36
	kw := max(170, W-kx)
	for _, g := range groups {
		span := float32(max(1, len(g.kids))) * rh
		ly := y0 + span/2
		lead := orgAgent(p, g.lead, 'l')
		lead.name = cmp.Or(lead.name, nui.T("Lead"))
		c.nodes = append(c.nodes, lead.at("l:"+g.lead.ID, 0, ly-23, lw, 46))
		for i, a := range g.kids {
			y := y0 + float32(i)*rh + rh/2
			kid := orgAgent(p, a, 'm')
			if a.Shown() == client.StatusWaiting {
				kid.waits = max(1, aps[a.ID])
			}
			c.links = append(c.links, orgLink{lw, ly, kx, y, kid.waits > 0})
			c.nodes = append(c.nodes, kid.at("m:"+a.ID, kx, y-15, kw, 30))
		}
		y0 += span + 10
	}
	return c
}

func orgWidget(p *nui.Page, _ *client.Workspace, ww, hh int) {
	st := orgStateOf(p.App)
	if ww == 1 && hh == 1 {
		n := nui.Pick(p, func(w *client.Workspace) int {
			n, proj := 0, orgProject(st, w)
			for _, t := range w.Tasks {
				if proj == orgAll || t.ProjectID == proj {
					n += len(members(w, t.ID))
				}
			}
			return n
		})
		kit.Stat(func() string { return fmt.Sprint(n.Get()) }, s.Color{}, func() string { return nui.T("members") }, func() string { return nui.T("Lead with {0} teammates", max(0, n.Get()-1)) })
		return
	}
	W := float32(ww)*178 + float32(ww-1)*14 - 28
	H := kit.BodyH(hh) - 6
	chart := nui.PickList(p, func(w *client.Workspace) orgChart {
		if proj := orgProject(st, w); proj != orgAll {
			return orgTeam(p, w, proj, W, H)
		}
		return orgTeams(p, w, W, H)
	})
	ui.Show(func() bool { return len(chart.Get().nodes) == 0 }, func() { nui.Note(nui.T("No agents yet.")) }, func() { orgStage(p, st, chart, ww, W, H) })
}

// orgStage is the diagram, panned and zoomed. Until the person does either
// it is fitted to the card, its controls' strip kept clear; Fit goes back
// to that.
func orgStage(p *nui.Page, st *orgState, chart *ui.Memo[orgChart], ww int, W, H float32) {
	k := nui.Tok()
	var stage ui.Element
	view := func() orgPan {
		if v := st.view.Get(); v.k != 0 {
			return v
		}
		w, h := W, H // the cells', until it is laid out
		if b := stage.Size().Get(); b.Width > 0 && b.Height > 0 {
			w, h = b.Width, b.Height
		}
		return orgFit(chart.Get().nodes, w, h)
	}
	zoom := func(x, y, f float32) { st.view.Set(view().zoomed(x, y, f)) }
	pan := func(dx, dy float32) {
		v := view()
		v.tx, v.ty = v.tx+dx, v.ty+dy
		st.view.Set(v)
	}
	held, at := ui.NewSignal(false), ui.Point{}
	// The stage is a button of its own: a press on it pans, and goes no
	// further (a click on the widget's background is not the widget's).
	ui.ButtonBase().Ref(&stage).Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Overflow(s.Clip), s.Radius(nui.RTile-2), s.Cursor(func() s.CursorShape {
		if held.Get() {
			return s.CursorGrabbing
		}
		return s.CursorGrab
	})).Label(nui.T("Organization")).Tooltip(nui.KeysText(nui.T("Drag to pan · ⌘ + wheel to zoom · click a member to open it"))).
		OnPinch(func(e ui.Pinch) { zoom(e.X, e.Y, e.Scale) }).
		OnScroll(func(e ui.ScrollEvent) bool {
			dx, dy := e.Distance()
			if e.Mods&(ui.Ctrl|ui.Super) == 0 {
				// On a phone a finger going sideways pans (a drag there is
				// the page's); one going down or up scrolls the page: the
				// widget never takes the page's scrolling.
				if p.Phone && orgSideways(dx, dy) {
					pan(-dx, 0)
					return true
				}
				return false // the page scrolls
			}
			rate := 0.0022
			if e.Precise || math.Abs(float64(dy)) < 50 {
				rate = 0.01
			}
			zoom(e.X, e.Y, float32(math.Exp(-float64(dy)*rate)))
			return true
		})
	if !p.Phone { // a phone's finger pans only sideways (above)
		stage.OnPointer(func(e ui.PointerEvent) {
			switch e.Kind {
			case ui.PointerPress:
				held.Set(e.Button == 0)
			case ui.PointerMove:
				if held.Peek() {
					pan(e.Window.X-at.X, e.Window.Y-at.Y)
				}
			default:
				held.Set(false)
			}
			at = e.Window
		})
	}
	stage.Children(func() {
		world := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(W), s.Height(func() float32 { return chart.Get().h }), ui.LivePose(func() s.Transform {
			v := view()
			return s.Transform{X: v.tx, Y: v.ty, Scale: v.k, OriginX: s.Frac(0), OriginY: s.Frac(0)}
		}))
		world.Draw(func(pt *ui.Painter, r ui.Rect) {
			for _, l := range chart.Peek().links {
				col := k.AccentLine
				if l.warn {
					col = k.Orange
				}
				mid := (l.x0 + l.x1) / 2
				path := (&ui.Path{}).MoveTo(r.X+l.x0, r.Y+l.y0).CubeTo(r.X+mid, r.Y+l.y0, r.X+mid, r.Y+l.y1, r.X+l.x1, r.Y+l.y1)
				pt.StrokePath(path, 1.5, col)
			}
		}).Children(func() {
			ui.For(func() []orgNode { return chart.Get().nodes }, func(n orgNode) string { return n.key }, func(n orgNode) { orgNodeView(p, st, n, ww) })
		})
		ui.Effect(func() {
			chart.Get()
			world.Repaint()
		})
		ui.Row().Style(s.Position(s.Absolute), s.Right(6), s.Bottom(6), s.Gap(3)).Children(func() {
			mid := func(f float32) func() {
				return func() { b := stage.LayoutBounds(); zoom(b.W/2, b.H/2, f) }
			}
			kit.MapControl("remove", nui.T("Zoom out")).OnClick(mid(1 / 1.15))
			kit.MapControl("", nui.T("Fit")).OnClick(func() { st.view.Set(orgPan{}) })
			kit.MapControl("add", nui.T("Zoom in")).OnClick(mid(1.15))
		})
	})
}

func orgNodeView(p *nui.Page, st *orgState, n orgNode, ww int) {
	k := nui.Tok()
	name := s.Of(s.FontSize(nui.FSSm), s.FontWeight(650), s.TextColor(k.Text), s.SingleLine(true), s.MinWidth(0))
	b := kit.Node(n.waits > 0).Style(s.Position(s.Absolute), s.Left(n.x), s.Top(n.y), s.Width(n.w), s.Height(n.h)).Label(n.name)
	if n.kind == 'p' {
		if i := slices.IndexFunc(p.Workspace().Projects, func(pr client.Project) bool { return pr.ID == n.id }); i >= 0 {
			nui.ContextMenu(b, p.App.ProjectMenu(p.Workspace().Projects[i]))
		}
		b.OnClick(func() { st.show(n.id) })
	} else {
		b.OnClick(func() { nui.OpenAgentID(p.App, n.id, false) })
	}
	state := func() {
		if n.waits > 0 {
			nui.Badge(n.waits, 16)
		} else {
			nui.StateMark(n.mark, 7)
		}
	}
	b.Children(func() {
		switch n.kind {
		case 'p':
			nui.Icon("folder", 14).Style(s.TextColor(k.Text2))
			ui.Text(n.name).Style(name, s.Shrink(1))
		case 't':
			kit.Avatar(n.icon, n.who, 18)
			ui.Text(n.name).Style(name, s.FontWeight(550), s.Grow(1), s.Shrink(1))
			if n.line != "" {
				kit.Faint(n.line).Style(s.NoShrink(true))
			}
			state()
		case 'l':
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				kit.Row().Style(s.Gap(6)).Children(func() {
					kit.Avatar(n.icon, n.who, 18)
					ui.Text(n.name).Style(name, s.Shrink(1))
					ui.Spacer()
					nui.StateMark(n.mark, 7)
				})
				kit.Faint(n.line)
			})
		default:
			kit.Avatar(n.icon, n.who, 18)
			ui.Text(n.name).Style(name, s.NoShrink(true), s.MaxWidth(96))
			if ww >= 3 {
				kit.Faint(n.line).Style(s.Grow(1))
			} else {
				ui.Spacer()
			}
			state()
		}
	})
}

// zoomed is the view zoomed by f (0.3…2), keeping the point x, y where it
// is.
func (v orgPan) zoomed(x, y, f float32) orgPan {
	to := max(.3, min(2, v.k*f))
	return orgPan{x - (x-v.tx)/v.k*to, y - (y-v.ty)/v.k*to, to}
}

// orgFit is the zoom and pan that show all of nodes in a stage vw × vh,
// centred, with a margin and the strip of the zoom controls at the foot
// kept free; never bigger than 1.
func orgFit(nodes []orgNode, vw, vh float32) orgPan {
	if len(nodes) == 0 {
		return orgPan{k: 1}
	}
	const margin, strip = 10, 30
	x0, y0, x1, y1 := nodes[0].x, nodes[0].y, nodes[0].x+nodes[0].w, nodes[0].y+nodes[0].h
	for _, n := range nodes[1:] {
		x0, y0 = min(x0, n.x), min(y0, n.y)
		x1, y1 = max(x1, n.x+n.w), max(y1, n.y+n.h)
	}
	cw, ch := x1-x0, y1-y0
	zoom := max(.3, min(1, (vw-2*margin)/cw, (vh-2*margin-strip)/ch))
	tx := (vw-cw*zoom)/2 - x0*zoom
	ty := margin + max(0, (vh-2*margin-strip-ch*zoom)/2) - y0*zoom
	return orgPan{tx, ty, zoom}
}
