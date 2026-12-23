package board

import (
	"cmp"
	"fmt"
	"math"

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
		Icon: "account_tree", Color: ui.Hex("#5856d6"), Page: "/board?view=graph",
		Sizes: [][2]int{{1, 1}, {2, 2}, {2, 3}, {4, 3}, {4, 4}},
		Extra: orgFilter,
		Draw:  orgWidget,
	})
}

// orgAll is the filter's value for every project.
const orgAll = "*"

// orgState is the widget's filter and view.
type orgState struct {
	project string  // orgAll, a project id, or "" for the busiest
	tx, ty  float32 // the pan
	k       float32 // the zoom (0: 1)
}

func orgStateOf(a *nui.App) *orgState {
	return nui.StateOf(a, "board.overview.org", func() *orgState { return &orgState{} })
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

func waitingAgent(w *client.Workspace, a client.Agent, aps map[string]int) bool {
	return a.Shown() == client.StatusWaiting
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
	if st.project == orgAll {
		return orgAll
	}
	for _, p := range w.Projects {
		if p.ID == st.project {
			return p.ID
		}
	}
	if b := busiestProject(w); b != "" {
		return b
	}
	return orgAll
}

func orgFilter(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	if ww == 1 && hh == 1 {
		return
	}
	st := orgStateOf(p.App)
	v := orgProject(st, w)
	opts := nui.Opts(orgAll, nui.T("All projects"))
	for _, pr := range w.Projects {
		opts = append(opts, nui.Option{Value: pr.ID, Label: cmp.Or(pr.Name, pr.ID)})
	}
	if nui.Dropdown(c.Key("org-filter"), &v, opts, nui.DropdownOpts{Small: true, Icon: "filter_list"}).Changed() {
		st.project, st.tx, st.ty, st.k = v, 0, 0, 0
	}
}

// orgNode is a node of the diagram: where it is, and what it draws.
type orgNode struct {
	key        string
	x, y, w, h float32
	warn       bool
	draw       func(c *ui.Context)
	click      func()
	menu       func(m *ui.Menu)
}

// orgLink is a curve from one node's right to another's left.
type orgLink struct {
	x0, y0, x1, y1 float32
	warn           bool
}

func orgWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	k := nui.Tok(c)
	st := orgStateOf(p.App)
	proj := orgProject(st, w)
	aps := nui.ApprovalsOf(w)
	if ww == 1 && hh == 1 {
		var team []client.Agent
		for _, t := range w.Tasks {
			if proj == orgAll || t.ProjectID == proj {
				team = append(team, members(w, t.ID)...)
			}
		}
		kit.Stat(c, fmt.Sprint(len(team)), ui.Color{}, nui.T("members"), nui.T("Lead with {0} teammates", max(0, len(team)-1)))
		return
	}
	W := float32(ww)*178 + float32(ww-1)*14 - 28
	H := float32(hh)*86 + float32(hh-1)*14 - 60
	var nodes []orgNode
	var links []orgLink
	mini := func(c *ui.Context, a client.Agent) { kit.Avatar(c, a.Icon, a.Name, 18) }
	open := func(a client.Agent) func() { return func() { nui.OpenAgent(p.App, a, false) } }
	CH := H
	if proj == orgAll {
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
		if len(rows) == 0 {
			nui.Note(c, nui.T("No agents yet."))
			return
		}
		const rh = 38
		CH = max(H, float32(len(rows))*rh)
		off := (CH - float32(len(rows))*rh) / 2
		lw := min(120, W*.3)
		kx := lw + 36
		kw := max(170, W-kx)
		for _, pr := range w.Projects {
			var ys []float32
			for i, r := range rows {
				if r.p.ID == pr.ID {
					ys = append(ys, off+float32(i)*rh+rh/2)
				}
			}
			if len(ys) == 0 {
				continue
			}
			y := (ys[0] + ys[len(ys)-1]) / 2
			for _, yy := range ys {
				links = append(links, orgLink{lw, y, kx, yy, false})
			}
			pr := pr
			nodes = append(nodes, orgNode{key: "p:" + pr.ID, x: 0, y: y - 17, w: lw, h: 34,
				draw: func(c *ui.Context) {
					nui.Icon(c, "folder", 14).TextColor(k.Text2)
					ui.Text(c, cmp.Or(pr.Name, pr.ID)).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
				},
				click: func() { st.project, st.tx, st.ty, st.k = pr.ID, 0, 0, 0 },
				menu:  p.App.ProjectMenu(pr)})
		}
		for i, r := range rows {
			y := off + float32(i)*rh + rh/2
			team := members(w, r.t.ID)
			lead := team[0]
			waiting := 0
			for _, a := range team {
				if a.ID == r.t.Lead {
					lead = a
				}
				if waitingAgent(w, a, aps) {
					waiting++
				}
			}
			t := r.t
			nodes = append(nodes, orgNode{key: "t:" + t.ID, x: kx, y: y - 15, w: kw, h: 30, warn: waiting > 0,
				draw: func(c *ui.Context) {
					mini(c, lead)
					ui.Text(c, t.Title).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					if len(team) > 1 {
						kit.Faint(c, nui.T("{0} members", len(team))).Shrink(0)
					}
					if waiting > 0 {
						nui.Badge(c, waiting, 16)
					} else {
						p.App.AgentMark(c, lead, 7)
					}
				},
				click: open(lead)})
		}
	} else {
		type grp struct {
			lead client.Agent
			kids []client.Agent
		}
		var groups []grp
		n := 0
		for _, t := range nui.SortTasks(w) {
			if t.ProjectID != proj {
				continue
			}
			team := members(w, t.ID)
			if len(team) == 0 {
				continue
			}
			g := grp{lead: team[0]}
			for _, a := range team {
				if a.ID == t.Lead || (t.Lead == "" && a.Role == client.RoleLead) {
					g.lead = a
				}
			}
			for _, a := range team {
				if a.ID != g.lead.ID {
					g.kids = append(g.kids, a)
				}
			}
			groups = append(groups, g)
			n += max(1, len(g.kids))
		}
		if len(groups) == 0 {
			nui.Note(c, nui.T("No agents yet."))
			return
		}
		rh := max(36, min(48, H/float32(n)))
		CH = max(H, float32(n)*rh+float32(len(groups)-1)*10)
		y0 := (CH - float32(n)*rh - float32(len(groups)-1)*10) / 2
		lw := min(150, W*.36)
		kx := lw + 36
		kw := max(170, W-kx)
		for _, g := range groups {
			span := float32(max(1, len(g.kids))) * rh
			ly := y0 + span/2
			lead := g.lead
			nodes = append(nodes, orgNode{key: "l:" + lead.ID, x: 0, y: ly - 23, w: lw, h: 46,
				draw: func(c *ui.Context) {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						kit.Row(c).Gap(6).Children(func() {
							mini(c, lead)
							ui.Text(c, cmp.Or(lead.Name, nui.T("Lead"))).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
							ui.Spacer(c)
							p.App.AgentMark(c, lead, 7)
						})
						kit.Faint(c, cmp.Or(client.StepOf(lead), lead.Activity, lead.TaskDesc))
					})
				},
				click: open(lead)})
			for i, a := range g.kids {
				y := y0 + float32(i)*rh + rh/2
				wait := waitingAgent(w, a, aps)
				links = append(links, orgLink{lw, ly, kx, y, wait})
				a := a
				nodes = append(nodes, orgNode{key: "m:" + a.ID, x: kx, y: y - 15, w: kw, h: 30, warn: wait,
					draw: func(c *ui.Context) {
						mini(c, a)
						ui.Text(c, a.Name).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text).SingleLine().Shrink(0).MaxWidth(96)
						if ww >= 3 {
							kit.Faint(c, cmp.Or(client.StepOf(a), a.Activity, a.TaskDesc)).Grow(1)
						} else {
							ui.Spacer(c)
						}
						if n := aps[a.ID]; n > 0 {
							nui.Badge(c, n, 16)
						} else {
							p.App.AgentMark(c, a, 7)
						}
					},
					click: open(a)})
			}
			y0 += span + 10
		}
	}
	// Until the person pans or zooms (st.k stays 0) the graph is fitted to
	// the card, its controls' strip kept clear; Fit goes back to that.
	zoom, tx, ty := st.k, st.tx, st.ty
	auto := st.k == 0
	// adopt takes the fitted view as the person's own, before a pan or zoom
	// moves it.
	adopt := func() {
		if auto {
			st.k, st.tx, st.ty = zoom, tx, ty
			auto = false
		}
	}
	// The stage is a button of its own: a press on it pans, and goes no
	// further (a click on the widget's background is not the widget's).
	stage := ui.ButtonBase(c.Key("org-stage")).Grow(1).MinHeight(0).MinWidth(0).Clip().Radius(nui.RTile - 2).
		Label(nui.T("Organization")).Tooltip(nui.T("Drag to pan · ⌘ + wheel to zoom · click a member to open it"))
	if auto {
		vb := stage.LayoutBounds() // last frame's: the first uses the cells'
		vw, vh := vb.W, vb.H
		if vw <= 0 || vh <= 0 {
			vw, vh = W, H
		}
		zoom, tx, ty = orgFit(nodes, vw, vh)
	}
	stage.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputZoom:
			adopt()
			orgZoomAt(st, ev.X, ev.Y, zoom*ev.Scale)
			return true
		case ui.InputScroll:
			if ev.Mods&(ui.Ctrl|ui.Super) == 0 {
				// On a phone a finger going sideways pans (a drag there is
				// the page's); one going down or up scrolls the page: the
				// widget never takes the page's scrolling.
				if p.Phone && orgSideways(ev.DX, ev.DY) {
					adopt()
					st.tx -= ev.DX
					return true
				}
				return false // the page scrolls
			}
			adopt()
			rate := 0.0022
			if ev.Precise || math.Abs(float64(ev.DY)) < 50 {
				rate = 0.01
			}
			orgZoomAt(st, ev.X, ev.Y, zoom*float32(math.Exp(-float64(ev.DY)*rate)))
			return true
		}
		return false
	})
	// A drag pans on a computer; a phone's finger pans only sideways (above).
	if !p.Phone {
		if dx, dy, ok := stage.Dragged(); ok && (dx != 0 || dy != 0) {
			adopt()
			st.tx += dx
			st.ty += dy
		}
	}
	if stage.Pressed() {
		stage.Cursor(ui.CursorGrabbing)
	} else {
		stage.Cursor(ui.CursorGrab)
	}
	stage.Children(func() {
		pan := ui.Box(c).Absolute().Left(0).Top(0).Size(W, CH).TransformOrigin(0, 0).
			Translate(tx, ty).Scale(zoom, zoom)
		pan.Draw(func(pt *ui.Painter, r ui.Rect) {
			for _, l := range links {
				col := k.AccentLine
				if l.warn {
					col = k.Orange
				}
				mid := (l.x0 + l.x1) / 2
				path := (&ui.Path{}).MoveTo(r.X+l.x0, r.Y+l.y0).CubeTo(r.X+mid, r.Y+l.y0, r.X+mid, r.Y+l.y1, r.X+l.x1, r.Y+l.y1)
				pt.StrokePath(path, 1.5, col)
			}
		})
		pan.Children(func() {
			for _, n := range nodes {
				b := kit.Node(c.Key(n.key), n.warn).Absolute().Left(n.x).Top(n.y).Size(n.w, n.h)
				if n.menu != nil {
					b.ContextMenu(n.menu)
				}
				if b.Clicked() && n.click != nil {
					n.click()
				}
				b.Children(func() { n.draw(c) })
			}
		})
		ui.Row(c).Absolute().Right(6).Bottom(6).Gap(3).Children(func() {
			if kit.MapControl(c, "remove", nui.T("Zoom out")).Clicked() {
				adopt()
				orgZoomAt(st, W/2, CH/2, zoom/1.15)
			}
			if kit.MapControl(c, "", nui.T("Fit")).Clicked() {
				st.tx, st.ty, st.k = 0, 0, 0
			}
			if kit.MapControl(c, "add", nui.T("Zoom in")).Clicked() {
				adopt()
				orgZoomAt(st, W/2, CH/2, zoom*1.15)
			}
		})
	})
}

// orgZoomAt zooms to to (0.3…2), keeping the point x, y where it is.
func orgZoomAt(st *orgState, x, y, to float32) {
	from := st.k
	if from == 0 {
		from = 1
	}
	to = max(.3, min(2, to))
	st.tx = x - (x-st.tx)/from*to
	st.ty = y - (y-st.ty)/from*to
	st.k = to
}

// orgFit is the zoom and pan that show all of nodes in a stage vw × vh,
// centred, with a margin and the strip of the zoom controls at the foot
// kept free; never bigger than 1.
func orgFit(nodes []orgNode, vw, vh float32) (zoom, tx, ty float32) {
	if len(nodes) == 0 {
		return 1, 0, 0
	}
	const margin, strip = 10, 30
	x0, y0, x1, y1 := nodes[0].x, nodes[0].y, nodes[0].x+nodes[0].w, nodes[0].y+nodes[0].h
	for _, n := range nodes[1:] {
		x0, y0 = min(x0, n.x), min(y0, n.y)
		x1, y1 = max(x1, n.x+n.w), max(y1, n.y+n.h)
	}
	cw, ch := x1-x0, y1-y0
	zoom = max(.3, min(1, (vw-2*margin)/cw, (vh-2*margin-strip)/ch))
	tx = (vw-cw*zoom)/2 - x0*zoom
	ty = margin + max(0, (vh-2*margin-strip-ch*zoom)/2) - y0*zoom
	return zoom, tx, ty
}
