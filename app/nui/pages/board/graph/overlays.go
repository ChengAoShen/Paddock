package graph

// What floats over the graph in screen space: the zoom control and the
// minimap (bottom right), the hover card, the phone's sheet; and the
// board toolbar's Layout popover (LayoutMenu).

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// denseGlass is the controls' glass over cards: denser, so text under
// them can't show through.
func denseGlass(c *ui.Context, e ui.Element) ui.Element {
	k := nui.Tok(c)
	return nui.Glass(c, e).Background(k.GlassBG.Over(k.SheetBG))
}

func (g *gview) allInView() bool {
	v, b := g.visible(), g.s.L.Bounds
	return v.X <= b.X+1 && v.Y <= b.Y+1 && v.X+v.W >= b.X+b.W-1 && v.Y+v.H >= b.Y+b.H-1
}

// screenRect is a node's rectangle on screen.
func (g *gview) screenRect(id string) (Rect, bool) {
	n := g.s.L.ByID[id]
	if n == nil {
		return Rect{}, false
	}
	v := g.s.v
	r := g.pos(n.ID, [4]float32{n.X, n.Y, n.W, n.H})
	return Rect{v.tx + r[0]*v.k, v.ty + r[1]*v.k, r[2] * v.k, r[3] * v.k}, true
}

const miniW, miniH = 180, 112

func (g *gview) corner() {
	c, k, s := g.c, g.k, g.s
	L := s.L
	agents := 0
	for _, n := range L.Nodes {
		if n.Agent != nil {
			agents++
		}
	}
	// The side panel takes the right side: no minimap under it.
	showMini := agents >= minimapAt && !g.allInView() && (s.selected == "" || g.p.Phone)
	ui.Column(c).Absolute().Right(16).Bottom(16).Gap(8).AlignItems(ui.End).Children(func() {
		if showMini {
			g.minimap()
		}
		h := float32(32)
		if g.p.Phone {
			h = 44
		}
		denseGlass(c, ui.Row(c).Height(h).Padding(0, 2).Radius(nui.RBtn).AlignItems(ui.Center)).Children(func() {
			btn := func(icon, label, tip string) ui.Element {
				b := ui.ButtonBase(c).Height(h-4).MinWidth(h-4).Padding(0, 6).Radius(6).Center().TextColor(k.Text2).Tooltip(tip)
				if b.Hovered() {
					b.Background(k.Hover).TextColor(k.Text)
				}
				b.Label(tip)
				return b.Children(func() {
					if icon != "" {
						nui.Icon(c, icon, 13)
					}
					if label != "" {
						ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text2).FontFeatures("tnum")
					}
				})
			}
			if btn("minus", "", nui.T("Zoom out (⌘−)")).Clicked() {
				g.zoomBy(0.8)
			}
			pctB := btn("", fmt.Sprintf("%d%%", int(math.Round(float64(s.v.k*100)))), nui.T("Actual size (⌘1)")).MinWidth(48)
			if pctB.Clicked() {
				g.zoomBy(1 / s.v.k)
			}
			if btn("plus", "", nui.T("Zoom in (⌘+)")).Clicked() {
				g.zoomBy(1.25)
			}
			ui.Box(c).Size(1, 16).Background(k.Hairline).Margin(0, 2)
			if btn("", nui.T("Fit"), nui.T("Fit to window (⌘0)")).Padding(0, 8).Clicked() {
				s.markUser("overlays.go:88")
				g.fitAll()
			}
		})
	})
}

// minimap: the whole graph small, the view's frame on it; a press or a
// drag goes there. It steps back while the card pointed at or chosen lies
// under it.
func (g *gview) minimap() {
	c, k, s := g.c, g.k, g.s
	L := s.L
	b := L.Bounds
	sc := min(miniW/(b.W+200), miniH/(b.H+200))
	ox, oy := (miniW-b.W*sc)/2-b.X*sc, (miniH-b.H*sc)/2-b.Y*sc
	// Dim while the hovered or selected card is under it.
	mx, my := s.W-16-miniW, s.H-16-32-8-miniH
	dim := false
	for _, id := range []string{s.hoverID, s.selected} {
		if id == "" {
			continue
		}
		if r, ok := g.screenRect(id); ok && r.X+r.W > mx-8 && r.X < mx+miniW+8 && r.Y+r.H > my-8 && r.Y < my+miniH+8 {
			dim = true
		}
	}
	v := g.visible()
	mini := denseGlass(c, ui.Box(c).Size(miniW, miniH).Radius(nui.RTile).Clip()).Label(nui.T("Minimap"))
	if dim {
		mini.Opacity(.12).IgnoreInput(true)
	}
	approvals := g.approvals
	mini.Draw(func(p *ui.Painter, r ui.Rect) {
		for _, gr := range L.Groups {
			if !gr.Collapsed && gr.Level == "region" {
				p.Fill(ui.Rect{X: r.X + ox + gr.X*sc, Y: r.Y + oy + gr.Y*sc, W: gr.W * sc, H: gr.H * sc}, k.Hairline, 0)
			}
		}
		for _, n := range L.Nodes {
			col := k.Dash
			switch {
			case n.Kind == KindSummary || n.Kind == KindStrip:
				col = k.Accent
			case n.Agent != nil && approvals[n.Agent.ID] > 0:
				col = k.Orange
			case n.Agent != nil:
				col = nui.StatusColor(c, n.Agent.Status)
			}
			p.Fill(ui.Rect{X: r.X + ox + n.X*sc, Y: r.Y + oy + n.Y*sc, W: max(1, n.W*sc), H: max(1, n.H*sc)}, col, 0)
		}
		x, y := max(0, ox+v.X*sc), max(0, oy+v.Y*sc)
		w, h := min(miniW-x, v.W*sc), min(miniH-y, v.H*sc)
		vr := ui.Rect{X: r.X + x, Y: r.Y + y, W: max(2, w), H: max(2, h)}
		p.Fill(vr, k.AccentSoft, 3)
		p.Stroke(vr, k.Accent, 3, 1.5)
	})
	if mini.Pressed() {
		if px, py, ok := mini.PointerPosition(); ok {
			wx, wy := (px-ox)/sc, (py-oy)/sc
			s.anim = nil
			s.markUser("overlays.go:149")
			s.lastInput = g.now
			s.v.tx, s.v.ty = s.W/2-wx*s.v.k, s.H/2-wy*s.v.k
			g.apply()
		}
	}
}

// hoverCard is an agent's full picture, after a moment on its card
// (treeops.tsx AgentHoverCard), with its machine when the work spans
// several.
func (g *gview) hoverCard() {
	c, k, s := g.c, g.k, g.s
	if s.hoverID == "" || s.drag.id != "" || g.p.Phone || s.hoverID == s.selected {
		return // the selected card's panel says it all
	}
	if wait := hoverDelay - g.now.Sub(s.hoverSince); wait > 0 {
		c.After(wait)
		return
	}
	n := s.L.ByID[s.hoverID]
	if n == nil || n.Agent == nil {
		return
	}
	var a *client.Agent
	for i := range g.w.Agents {
		if g.w.Agents[i].ID == n.Agent.ID {
			a = &g.w.Agents[i]
		}
	}
	if a == nil {
		return
	}
	r, _ := g.screenRect(n.ID)
	const cw = 280
	x := r.X + r.W + 12
	if x+cw+12 > s.W {
		x = r.X - cw - 12
	}
	y := min(max(8, r.Y), s.H-220)
	ui.Column(c).Absolute().Left(x).Top(y).Width(cw).Gap(8).IgnoreInput(true).ZIndex(20).Children(func() {
		hc := ui.Column(c).Padding(12, 14).Gap(6).Radius(nui.RTile).Background(k.FrostBG.Over(k.SheetBG)).Border(1, k.FrostBorder).
			Shadow(0, 8, 32, 0, k.GlassShadow)
		hc.Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).MarginBottom(2).Children(func() {
				nui.Mark(c, a.Icon, a.ProgramName, 28)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, CardName(*a)).FontSize(nui.FS).FontWeight(600).TextColor(k.Text)
					sub := a.ProgramName
					if w, ok := sourceNames[a.NameSource]; ok {
						sub += " · " + nui.T(w)
					}
					nui.Faint(c, sub).SingleLine()
				})
			})
			row := func(label, value string, mono bool) {
				if value == "" {
					return
				}
				ui.Row(c).Gap(10).MinWidth(0).Children(func() {
					ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text3).Width(56).Shrink(0)
					t := ui.Text(c, value).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1)
					if mono {
						t.Font(nui.Mono)
					}
				})
			}
			row(nui.T("Model"), a.Model, true)
			row(nui.T("Machine"), a.Device, false)
			by := a.DelegatedBy
			if by == "" && a.Origin == "" && !IsAdvisor(a) { // an advisor takes no tasks
				by = a.ParentID
			}
			byName := nui.WhoName(g.w, by)
			var fork string
			for _, x := range g.w.Agents {
				if a.Origin != "" && x.ID == a.Origin {
					fork = x.Name
				}
			}
			row(nui.T("Task from"), byName, false)
			row(nui.T("Forked from"), fork, false)
			if a.TaskDesc != "" {
				ui.Box(c).Height(1).Background(k.Hairline).MarginTop(2)
				ui.Text(c, a.TaskDesc).FontSize(nui.FSSm).TextColor(k.Text2).LineHeight(1.45).MaxLines(4)
			}
		})
		if g.machines.multi {
			m := g.machines.of(a)
			nui.Glass(c, ui.Column(c).Padding(8, 12).Gap(4).Radius(nui.RTile)).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(8, 8).Radius(2).Background(machineColor(k, m.slot))
					ui.Text(c, m.name).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
					if m.online && m.dev != nil && m.dev.Latency > 0 {
						nui.Faint(c, nui.T("{0} ms", m.dev.Latency))
					}
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					col, word, d := k.Text3, nui.T("Offline, reconnecting"), k.Gray
					if m.online {
						col, word, d = k.GreenFG, nui.T("Online"), k.Green
					}
					dot(c, d, 7)
					ui.Text(c, word).FontSize(nui.FSSm).TextColor(col)
					if m.dev != nil && m.dev.OS != "" {
						nui.Faint(c, m.dev.OS).SingleLine()
					}
				})
			})
		}
	})
}

var sourceNames = map[string]string{"user": "Named by you", "delegate": "Named by its lead", "auto": "Named from its task", "fallback": "Default name"}

// sheetView is a node's details on a phone, in a sheet from the bottom.
func (g *gview) sheetView() {
	c, k, s := g.c, g.k, g.s
	if s.sheet == "" {
		return
	}
	var a *client.Agent
	for i := range g.w.Agents {
		if g.w.Agents[i].ID == s.sheet {
			a = &g.w.Agents[i]
		}
	}
	if a == nil {
		s.sheet = ""
		return
	}
	back := ui.ButtonBase(c).Absolute().Fill().Background(k.Text.Alpha(.12)).AlignItems(ui.End).Justify(ui.Center).ZIndex(20).Label(nui.T("Close"))
	if back.Clicked() {
		s.sheet = ""
	}
	back.Children(func() {
		panel := nui.Glass(c, ui.Column(c).Width(min(520, s.W-16)).Margin(0, 0, 8, 0).Padding(16).Gap(8).Radius(22))
		panel.Pressed() // a press on the sheet stays in it
		panel.Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				nui.Mark(c, a.Icon, a.ProgramName, 34)
				ui.Column(c).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, CardName(*a)+" · "+a.ProgramName).FontSize(16).FontWeight(600).TextColor(k.Text).SingleLine()
					nui.Faint(c, modelLine(a, g.w, false)).SingleLine()
				})
				if nui.IconBtn(c, "xmark", nui.T("Close"), 14).Clicked() {
					s.sheet = ""
				}
			})
			ui.Row(c).Gap(6).Wrap().Children(func() {
				if n := g.approvals[a.ID]; n > 0 {
					pill(c, nui.T("Awaiting approval · {0}", n), nui.ToneWarn, nui.FSXs)
				} else {
					g.statePill(a, nui.FSXs)
				}
				if a.Mode == "bypass" {
					g.bypass(a, nui.FSXs)
				}
			})
			if a.Activity != "" {
				ui.Text(c, ShortPaths(a.Activity)).FontSize(nui.FSSm).TextColor(k.Text)
			}
			kv := func(label, value string) {
				if value == "" {
					return
				}
				ui.Row(c).Gap(8).Children(func() {
					nui.Faint(c, label).Width(64)
					ui.Text(c, value).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
				})
			}
			for _, t := range g.w.Tasks {
				if t.ID == a.TaskID {
					kv(nui.T("Task"), t.Title)
				}
			}
			kv(nui.T("Machine"), a.Device)
			kv("Tokens", tokens(a.TokensIn+a.TokensOut))
			kv(nui.T("Cost"), money(a.CostUSD))
			if nui.Btn(c, nui.T("Open conversation"), "", nui.BtnPrimary, nui.BtnMd).Height(44).Clicked() {
				s.sheet = ""
				g.act("open", a.ID)
			}
			if t := findTask(g.w, a.TaskID); IsAdvisor(a) && t != nil && t.Advisor != nil && t.Lead != "" && g.advisorOps() &&
				nui.Btn(c, nui.T("Ask the advisor…"), "suggest", nui.BtnDefault, nui.BtnMd).Height(44).Clicked() {
				s.sheet = ""
				s.ask = askDlg{open: true, task: t.ID, lead: t.Lead}
			}
			if n := s.L.ByID[a.ID]; n != nil && g.canLink(n, a) {
				ui.Row(c).Gap(8).Children(func() {
					if nui.Btn(c, nui.T("Move under…"), "attach", nui.BtnDefault, nui.BtnMd).Height(44).Grow(1).Clicked() {
						s.sheet = ""
						g.act("move-under", a.ID)
					}
					if client.CanDetach(g.w, a.ID) && nui.Btn(c, nui.T("Detach from team"), "", nui.BtnDefault, nui.BtnMd).Height(44).Grow(1).Clicked() {
						s.sheet = ""
						g.act("detach", a.ID)
					}
				})
			}
		})
	})
}

// ── The toolbar's Layout popover ──

var layoutOpen bool

// LayoutMenu is the board toolbar's Layout button (canvas.tsx
// LayoutMenu): grouping, folding, spacing, direction, and Tidy up, in a
// glass popover. A dot on it says cards were dragged by hand.
func LayoutMenu(c *ui.Context) ui.Element {
	k := nui.Tok(c)
	pr := CurrentPrefs()
	b := nui.Frost(c, ui.ButtonBase(c).Size(32, 32).Radius(nui.RBtn).Center()).Label(nui.T("Layout")).Tooltip(nui.T("Layout"))
	if layoutOpen {
		b.BorderColor(k.AccentLine)
	}
	dragged := len(pr.Pos[pr.GroupBy]) > 0
	b.Children(func() {
		nui.Icon(c, "square.grid.2x2", 15).TextColor(k.Text2)
		if dragged {
			ui.Box(c).Absolute().Right(4).Top(4).Size(6, 6).Radius(3).Background(k.Accent)
		}
	})
	if b.Clicked() {
		layoutOpen = !layoutOpen
	}
	ui.PopoverBase(c, b, &layoutOpen, func(panel ui.Element) {
		panel.Margin(8, 0, 0, 0).Padding(16).Radius(nui.RTile).Background(k.GlassBG.Over(k.SheetBG)).Border(1, k.GlassBorder).
			Shadow(0, 8, 32, 0, k.GlassShadow).MinWidth(300)
		ui.Grid(c).Columns(2).GapX(16).GapY(8).AlignItems(ui.Center).Children(func() {
			label := func(s string) { ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine() }
			label(nui.T("Group"))
			grp := string(pr.GroupBy)
			var gopts []nui.Option
			for _, x := range GroupBys {
				gopts = append(gopts, nui.Option{Value: string(x), Label: nui.T(GroupWords[x])})
			}
			if nui.Dropdown(c, &grp, gopts, nui.DropdownOpts{}).Changed() {
				SetPrefs(func(p *Prefs) { p.GroupBy = GroupBy(grp) })
			}
			label(nui.T("Folding"))
			base := string(pr.Base)
			var fopts []nui.Option
			for _, x := range []FoldBase{"open", "closed", "auto"} {
				fopts = append(fopts, nui.Option{Value: string(x), Label: nui.T(FoldWords[x])})
			}
			if nui.Dropdown(c, &base, fopts, nui.DropdownOpts{}).Changed() {
				QuickFold(FoldBase(base))
			}
			label(nui.T("Spacing"))
			sp := string(pr.Spacing)
			if nui.Seg(c, &sp, nui.Opts("compact", nui.T("Compact"), "spacious", nui.T("Spacious"))).Changed() {
				SetPrefs(func(p *Prefs) { p.Spacing = Spacing(sp) })
			}
			label(nui.T("Direction"))
			dir := string(pr.Dir)
			if nui.Seg(c, &dir, nui.Opts("lr", nui.T("Left to right"), "tb", nui.T("Top down"))).Changed() {
				SetPrefs(func(p *Prefs) { p.Dir = Dir(dir) })
			}
			ui.Box(c)
			if nui.Btn(c, nui.T("Tidy up"), "", nui.BtnDefault, nui.BtnMd).Tooltip(nui.T("Lay out again, forgetting dragged positions")).Clicked() {
				Tidy()
				layoutOpen = false
			}
		})
	})
	return b
}

// SortMenu is the board toolbar's Sort dropdown, bound to the preferences.
func SortMenu(c *ui.Context) ui.Element {
	pr := CurrentPrefs()
	v := string(pr.Sort)
	var opts []nui.Option
	for _, m := range SortModes {
		opts = append(opts, nui.Option{Value: string(m), Label: nui.T(SortWords[m])})
	}
	d := nui.Dropdown(c, &v, opts, nui.DropdownOpts{})
	if d.Changed() {
		SetPrefs(func(p *Prefs) { p.Sort = SortMode(v) })
	}
	return d
}
