package graph

// What floats over the graph in screen space: the zoom control, the idle
// members left out and the minimap (bottom right), the hover card, the phone's sheet. The board
// toolbar's Layout popover is the board's (board/toolbar.go).

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// denseGlass is the controls' glass over cards: denser, so text under
// them can't show through.
func denseGlass(e ui.Element) ui.Element {
	k := nui.Tok()
	return nui.Glass(e).Style(style.Background(k.GlassBG.Over(k.SheetBG)))
}

// screenRect is a card's rectangle in the canvas.
func (g *gview) screenRect(id string) (Rect, bool) {
	if g.s.lay.Get().ByID[id] == nil {
		return Rect{}, false
	}
	v, r := g.s.view.Get(), g.pos(id)
	return Rect{v.tx + r[0]*v.k, v.ty + r[1]*v.k, r[2] * v.k, r[3] * v.k}, true
}

const miniW, miniH = 180, 112

// corner is the zoom control, the legend's button and the minimap.
func (g *gview) corner() {
	k, s := g.k, g.s
	h := float32(32)
	if g.p.Phone {
		h = 44
	}
	ui.Column().Style(style.Position(style.Absolute), style.Right(16), style.Bottom(16), style.Gap(8), style.Align(style.End)).Children(func() {
		ui.Show(func() bool {
			agents, L, size := 0, s.lay.Get(), g.size.Get()
			for _, n := range L.Nodes {
				if n.Agent != nil {
					agents++
				}
			}
			v, b := visibleIn(s.view.Get(), size.Width, size.Height), L.Bounds
			all := v.X <= b.X+1 && v.Y <= b.Y+1 && v.X+v.W >= b.X+b.W-1 && v.Y+v.H >= b.Y+b.H-1
			return agents >= minimapAt && !all
		}, g.minimap)
		denseGlass(ui.Row().Style(style.Height(h), style.Padding(0, 2), style.Radius(nui.RBtn), style.Align(style.Center))).Children(func() {
			btn := func(tip string, click func(), body func()) ui.Element {
				return cornerButton(h).Label(nui.KeysText(tip)).Tooltip(nui.KeysText(tip)).Children(body).OnClick(click)
			}
			line := func() {
				ui.Box().Style(style.Width(1), style.Height(16), style.Background(k.Hairline), style.Margin(0, 2))
			}
			word := style.Of(style.FontSize(nui.FSSm), style.TextColor(k.Text2), style.FontFeatures("tnum"))
			ui.Show(func() bool { return g.hidden() > 0 || CurrentPrefs(g.p.App).ShowAsleep }, func() {
				g.idleButton(h)
				line()
			})
			g.legendButton(h) // legend.go
			line()
			btn(nui.T("Zoom out (⌘−)"), func() { g.zoomBy(0.8) }, func() { nui.Icon("minus", 13) })
			btn(nui.T("Actual size (⌘1)"), func() { g.zoomBy(1 / s.view.Peek().k) }, func() {
				ui.Text(func() string { return fmt.Sprintf("%d%%", int(math.Round(float64(s.view.Get().k*100)))) }).Style(word)
			}).Style(style.MinWidth(48))
			btn(nui.T("Zoom in (⌘+)"), func() { g.zoomBy(1.25) }, func() { nui.Icon("plus", 13) })
			line()
			btn(nui.T("Fit to window (⌘0)"), g.fitAll, func() { ui.Text(nui.T("Fit")).Style(word) }).Style(style.Padding(0, 8))
		})
	})
}

// idleButton says how many idle members the graph leaves out (they are
// hidden by default: FilterAsleep) and shows them; shown, it hides them.
// Where the graph is narrow it is short.
func (g *gview) idleButton(h float32) {
	k, a := g.k, g.p.App
	shown := func() bool { return CurrentPrefs(a).ShowAsleep }
	words := func() (say, do string) {
		if shown() {
			return nui.T("Idle members shown"), nui.T("Hide")
		}
		return nui.T("{0} idle members hidden", g.hidden()), nui.T("Show")
	}
	label := func() string { say, do := words(); return say + " · " + do }
	wide := func() bool { return g.size.Get().Width >= 560 }
	cornerButton(h).Label(label).Tooltip(label).Style(style.Padding(0, 8), style.Gap(6)).Children(func() {
		ui.Show(wide, func() {
			ui.Text(func() string { say, _ := words(); return say }).Style(style.FontSize(nui.FSSm), style.SingleLine(true))
		}, func() {
			ui.Text(func() string { return nui.T("{0} idle", g.hidden()) }).Style(style.FontSize(nui.FSSm), style.SingleLine(true)).Hidden(shown)
		})
		ui.Text(func() string { _, do := words(); return do }).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(k.AccentInk), style.SingleLine(true))
	}).OnClick(func() { SetPrefs(a, func(p *Prefs) { p.ShowAsleep = !p.ShowAsleep }) })
}

// cornerButton is a button of the corner's row, h high.
func cornerButton(h float32) ui.Element {
	k := nui.Tok()
	return ui.ButtonBase().Style(style.Height(h-4), style.MinWidth(h-4), style.Padding(0, 6), style.Radius(6), style.TextColor(k.Text2),
		style.Hover(style.Background(k.Hover), style.TextColor(k.Text)))
}

// minimap: the whole graph small, the view's frame on it; a press or a
// drag goes there. It steps back while the card pointed at or chosen lies
// under it.
func (g *gview) minimap() {
	k, s := g.k, g.s
	// place is where the world is on it.
	place := func(b Rect) (sc, ox, oy float32) {
		sc = min(miniW/(b.W+200), miniH/(b.H+200))
		return sc, (miniW-b.W*sc)/2 - b.X*sc, (miniH-b.H*sc)/2 - b.Y*sc
	}
	dim := func() bool {
		size := g.size.Get()
		x, y := size.Width-16-miniW, size.Height-16-32-8-miniH
		for _, id := range []string{s.hover.Get(), s.selected.Get()} {
			if r, ok := g.screenRect(id); ok && r.X+r.W > x-8 && r.X < x+miniW+8 && r.Y+r.H > y-8 && r.Y < y+miniH+8 {
				return true
			}
		}
		return false
	}
	mini := denseGlass(ui.Box().Style(style.Width(miniW), style.Height(miniH), style.Radius(nui.RTile), style.Overflow(style.Clip))).Label(nui.T("Minimap")).
		Style(ui.LiveOpacity(func() float32 {
			if dim() {
				return .12
			}
			return 1
		})).IgnoreInput(dim)
	mini.Draw(func(p *ui.Painter, r ui.Rect) {
		L, waits, v := s.lay.Peek(), g.factsM.Peek().approvals, g.visible()
		sc, ox, oy := place(L.Bounds)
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
			case n.Agent != nil && waits[n.Agent.ID] > 0:
				col = k.Orange
			case n.Agent != nil:
				col = nui.StatusColor(n.Agent.Status)
			}
			p.Fill(ui.Rect{X: r.X + ox + n.X*sc, Y: r.Y + oy + n.Y*sc, W: max(1, n.W*sc), H: max(1, n.H*sc)}, col, 0)
		}
		x, y := max(0, ox+v.X*sc), max(0, oy+v.Y*sc)
		vr := ui.Rect{X: r.X + x, Y: r.Y + y, W: max(2, min(miniW-x, v.W*sc)), H: max(2, min(miniH-y, v.H*sc))}
		p.Fill(vr, k.AccentSoft, 3)
		p.Border(vr, k.Accent, 1.5, 3)
	})
	repaints(mini, func() { s.lay.Get(); s.view.Get(); g.f() })
	held := false
	mini.OnPointer(func(e ui.PointerEvent) {
		if e.Kind != ui.PointerMove {
			held = e.Kind == ui.PointerPress
		}
		if !held {
			return
		}
		sc, ox, oy := place(s.lay.Peek().Bounds)
		k := s.view.Peek().k
		g.moveTo(viewT{s.W/2 - (e.X-ox)/sc*k, s.H/2 - (e.Y-oy)/sc*k, k})
	})
}

// hoverVM is what the hover card says.
type hoverVM struct {
	id, icon, program, name, sub string
	model, machine, by, fork     string
	task, now                    string
	multi, online                bool // the machine's part shows; it is online
	slot                         int
	at, latency, os              string
}

func (g *gview) hoverVM() hoverVM {
	s := g.s
	id := s.hover.Get()
	if id == "" || g.p.Phone || s.drag.Get().id != "" || id == s.selected.Get() || // the selected card's panel says it all
		!g.docked.Get() && s.selected.Get() != "" { // the floating card (popCard) has the room beside the cards
		return hoverVM{}
	}
	w := g.w()
	a := agentByID(w, id)
	if a == nil || s.lay.Get().ByID[id] == nil || a.BgTask != "" && a.Activity != "" { // a background task's tooltip is its last output
		return hoverVM{}
	}
	v := hoverVM{id: id, icon: a.Icon, program: a.ProgramName, name: CardName(*a), sub: a.ProgramName, model: a.Model, machine: a.Device, task: a.TaskDesc, now: g.nowLine(a)}
	if w, ok := sourceNames[a.NameSource]; ok {
		v.sub += " · " + nui.T(w)
	}
	by := a.DelegatedBy
	if by == "" && a.Origin == "" && !IsAdvisor(a) { // an advisor takes no tasks
		by = a.ParentID
	}
	v.by = nui.WhoName(w, by)
	if o := agentByID(w, a.Origin); a.Origin != "" && o != nil {
		v.fork = o.Name
	}
	if f := g.f(); f.machines.multi {
		m := f.machines.of(a)
		v.multi, v.online, v.slot, v.at = true, m.online, m.slot, m.name
		if m.dev != nil {
			v.os = m.dev.OS
			if m.online && m.dev.Latency > 0 {
				v.latency = nui.T("{0} ms", m.dev.Latency)
			}
		}
	}
	return v
}

// hoverCard is an agent's full picture, after a moment on its card
// (treeops.tsx AgentHoverCard), with its machine when the work spans
// several.
func (g *gview) hoverCard() {
	k, s := g.k, g.s
	const cw = 280
	ui.DynamicOn(g.hoverVM, func(v hoverVM) {
		if v.id == "" {
			return
		}
		var el ui.Element
		narrow := g.beside(v.id, cw, &el) // a narrow area: where it covers least of the others
		at := func() style.Transform {
			if !g.docked.Get() {
				return narrow()
			}
			size := g.size.Get()
			r, _ := g.screenRect(v.id)
			x := r.X + r.W + 12
			if x+cw+12 > size.Width {
				x = r.X - cw - 12
			}
			return style.Transform{X: x, Y: min(max(8, r.Y), size.Height-220)}
		}
		small := style.Of(style.FontSize(nui.FSSm), style.TextColor(k.Text))
		ui.Column().Ref(&el).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(cw), style.Gap(8), style.ZIndex(20), ui.LivePose(at)).IgnoreInput(true).Children(func() {
			kit.Fill(ui.Column().Style(style.Padding(12, 14), style.Gap(6)), k.FrostBG.Over(k.SheetBG), nui.RTile).
				Style(style.BorderWidth(1), style.BorderColor(k.FrostBorder), style.Shadow(style.BoxShadow{Y: 8, Blur: 32, Color: k.GlassShadow})).Children(func() {
				ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Margin(0, 0, 2, 0)).Children(func() {
					nui.Mark(v.icon, v.program, 28)
					ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						ui.Text(v.name).Style(style.FontSize(nui.FS), style.FontWeight(600), style.TextColor(k.Text))
						nui.Faint(v.sub).Style(style.SingleLine(true))
					})
				})
				row := func(label, value string, look ...style.Attr) {
					if value == "" {
						return
					}
					ui.Row().Style(style.Gap(10), style.MinWidth(0)).Children(func() {
						ui.Text(label).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text3), style.Width(56), style.NoShrink(true))
						ui.Text(value).Style(small, one, style.Shrink(1)).Style(look...)
					})
				}
				row(nui.T("Model"), v.model, style.Font(nui.Mono))
				row(nui.T("Machine"), v.machine)
				row(nui.T("Task from"), v.by)
				row(nui.T("Forked from"), v.fork)
				ui.Row().Style(style.Gap(10), style.MinWidth(0), style.Align(style.Start)).Children(func() {
					ui.Text(nui.T("Now")).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text3), style.Width(56), style.NoShrink(true))
					ui.Text(v.now).Style(small, style.MaxLines(3), style.Shrink(1), style.MinWidth(0))
				})
				if v.task != "" {
					ui.Box().Style(style.Height(1), style.Background(k.Hairline), style.Margin(2, 0, 0, 0))
					ui.Text(v.task).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text2), style.LineHeight(1.45), style.MaxLines(4))
				}
			})
			if !v.multi {
				return
			}
			denseGlass(ui.Column().Style(style.Padding(8, 12), style.Gap(4), style.Radius(nui.RTile))).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					kit.Fill(ui.Box().Style(style.Width(8), style.Height(8)), machineColor(k, v.slot), 2)
					ui.Text(v.at).Style(small, one, style.FontWeight(600), style.Grow(1))
					nui.Faint(v.latency)
				})
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					col, word, d := k.Text3, nui.T("Offline, reconnecting"), k.Gray
					if v.online {
						col, word, d = k.GreenFG, nui.T("Online"), k.Green
					}
					nui.Dot(d, 7)
					ui.Text(word).Style(style.FontSize(nui.FSSm), style.TextColor(col))
					nui.Faint(v.os).Style(style.SingleLine(true))
				})
			})
		})
	})
	ui.OnCleanup(func() {
		if s.hoverStop != nil {
			s.hoverStop()
		}
	})
}

var sourceNames = map[string]string{"user": "Named by you", "delegate": "Named by its lead", "auto": "Named from its task", "fallback": "Default name"}

// sheetView is an agent's details on a phone, in the sheet from the bottom.
func (g *gview) sheetView() {
	k, s := g.k, g.s
	ui.DynamicOn(s.sheet.Get, func(id string) {
		if id == "" {
			return
		}
		a := g.agent(id)
		open := ui.NewSignal(true)
		ui.Watch(func() bool { return open.Get() && agentByID(g.w(), id) != nil }, func(on, _ bool) {
			if !on {
				s.sheet.Set("")
			}
		})
		shut := func(do func()) func() { return func() { open.Set(false); do() } }
		tall := style.Height(44)
		kit.Sheet(open, func() string { return CardName(a()) }, func(func()) {
			v := ui.NewMemo(func() sideVM { return g.sideVM(a()) })
			g.who(a, 34, 16, g.modelOf, func() {})
			g.statePills(id, v)
			nui.ShownLine(func() string { return nui.ShortPaths(a().Activity) }, nil, style.FontSize(nui.FSSm), style.TextColor(k.Text))
			kv := func(label string, value func() string) {
				ui.Show(func() bool { return value() != "" }, func() {
					ui.Row().Style(style.Gap(8)).Children(func() {
						nui.Faint(label).Style(style.Width(64))
						ui.Text(value).Style(one, style.FontSize(nui.FSSm), style.TextColor(k.Text), style.Grow(1))
					})
				})
			}
			kv(nui.T("Task"), func() string {
				if t := findTask(g.w(), a().TaskID); t != nil {
					return t.Title
				}
				return ""
			})
			kv(nui.T("Machine"), func() string { return a().Device })
			kv("Tokens", func() string { return tokens(a().TokensIn + a().TokensOut) })
			kv(nui.T("Cost"), func() string { return money(a().CostUSD) })
			nui.Btn(nui.T("Open conversation"), "", nui.BtnPrimary, nui.BtnMd).Style(tall).OnClick(shut(func() { g.act("open", id) }))
			ui.Show(func() bool { return g.asksOf(a()) != nil }, func() {
				nui.Btn(nui.T("Ask the advisor…"), "suggest", nui.BtnDefault, nui.BtnMd).Style(tall).OnClick(shut(func() { g.askAdvisor(g.asksOf(a())) }))
			})
			ui.Show(func() bool { n := g.s.lay.Get().ByID[id]; return n != nil && g.canLink(*n) }, func() {
				ui.Row().Style(style.Gap(8)).Children(func() {
					nui.Btn(nui.T("Move under…"), "attach", nui.BtnDefault, nui.BtnMd).Style(tall, style.Grow(1)).OnClick(shut(func() { g.moveUnder(id) }))
					ui.Show(func() bool { return client.CanDetach(g.w(), id) }, func() {
						nui.Btn(nui.T("Detach from team"), "", nui.BtnDefault, nui.BtnMd).Style(tall, style.Grow(1)).OnClick(shut(func() { g.detach(id) }))
					})
				})
			})
		}, nil)
	})
}
