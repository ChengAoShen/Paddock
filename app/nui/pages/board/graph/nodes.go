package graph

// The graph's cards (canvas_nodes.tsx): agents in four levels of detail
// (far — logo and status; mid — and name; normal — and model, one line of
// activity; near — and the last message, pending count, cost), the
// folded trees and regions, the "+N sub-agents" chips, workflow cards,
// the region and tree heads, and a card's hover actions and menu.
//
// One level shows at a time: when the zoom crosses a threshold the card
// shows the new level alone (the web crossfades both, and their text
// overlaps for a moment).

import (
	"github.com/egoist/mygo/ui"
	"math"
	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"strings"
)

// ── Cards ──

// node builds one card where the layout puts it.
func (g *gview) node(n *Node, lifted bool) {
	c, s := g.c, g.s
	r := g.pos(n.ID, [4]float32{n.X, n.Y, n.W, n.H})
	isHit := false
	if n.Agent != nil {
		isHit = g.hitSet[n.Agent.ID]
	} else if n.Sum != "" {
		isHit = g.hitSet[baseKey(n.Sum)]
	}
	dim := (len(g.hits) > 0 && !isHit) || n.Ghost
	if s.link.from != "" && (n.Agent == nil || n.Agent.ID != s.link.from && !g.linkOK[n.Agent.ID]) {
		dim = true // where the line may not end
	}
	op := float32(1)
	if dim {
		op = .32
	}
	if t0, ok := s.fade[n.ID]; ok && !g.fresh {
		p := min(1, float32(g.now.Sub(t0))/float32(glide))
		if p < 1 {
			g.c.AnimationFrame()
		}
		op *= p
	}
	s.built[n.ID] = true
	wrap := g.place(ui.Box(c.Key("n:"+n.ID)), r[0], r[1], r[2], r[3])
	if op < 1 {
		wrap.Opacity(op)
	}
	wrap.Children(func() {
		switch n.Kind {
		case KindSummary:
			g.summary(n, isHit)
		case KindStrip:
			g.strip(n)
		case KindChip:
			g.chip(n)
		case KindWf:
			g.wfCard(n)
		default:
			g.agentCard(n, isHit, lifted)
		}
	})
	_ = s
}

// ring draws an outline around a card (CSS outline with an offset).
func ring(p *ui.Painter, r ui.Rect, off, radius, width float32, col ui.Color) {
	o := off + width/2
	p.Stroke(ui.Rect{X: r.X - o, Y: r.Y - o, W: r.W + 2*o, H: r.H + 2*o}, col, radius+o, width)
}

func (g *gview) agentCard(n *Node, isHit, lifted bool) {
	c, k, s := g.c, g.k, g.s
	a := n.Agent
	pend := g.approvals[a.ID]
	m := g.machines.of(a)
	plan := a.Planned // a teammate not started yet: dimmed and dashed, nothing to open
	off := !m.online
	running := (a.Status == client.StatusRunning || a.Status == client.StatusStarting) && !off
	waiting := (pend > 0 || a.Status == client.StatusWaiting) && !off
	sub := n.Kind == KindSub
	radius := float32(nui.RStrip)
	if sub {
		radius = nui.RTile
	}
	border := k.FrostBorder
	advisor := n.Kind == KindAdvisor
	if n.Kind == KindLead {
		border = accentLine(k)
	}
	if advisor {
		border = k.Dash // a muted outline: it advises, it does not work
	}
	if a.Status == client.StatusError {
		border = k.Red.Alpha(.55)
	}
	if nui.Sleeping(*a) && a.Status != client.StatusError {
		border = k.Dash
	}
	card := kit.Fill(ui.Column(c).Fill(), k.FrostBG, radius).Border(1, border).
		InsetShadow(0, 1, 0, 0, k.GlassHighlight).Label(CardName(*a))
	if off || plan || a.Draft { // a draft is dashed as a planned teammate is (drafts.go)
		card.BorderStyle(ui.BorderDashed)
	}
	selected := s.selected == a.ID
	hovered := card.Hovered()
	switch {
	case selected:
		card.Shadow(0, 8, 32, 0, k.GlassShadow).Shadow(0, 0, 0, 6, k.AccentGlow)
	case lifted:
		card.Shadow(0, 8, 32, 0, k.GlassShadow).Shadow(0, 12, 40, 0, k.GlassShadow)
	case hovered:
		card.Shadow(0, 8, 32, 0, k.GlassShadow).Shadow(0, 0, 0, 3, k.AccentGlow)
	default:
		card.Shadow(0, 2, 12, 0, k.AccentGlow)
	}
	still := g.fresh || !g.motion
	glow := vendorColor(k, a.Icon)
	if running {
		card.Draw(func(p *ui.Painter, r ui.Rect) {
			al := float32(.6)
			if !still {
				if g.shown() {
					p.AnimationFrameRate(glowFPS)
				}
				t := float64(p.Now().UnixMilli()%6400) / 3200 // 0..2, alternate
				if t > 1 {
					t = 2 - t
				}
				e := float32((1 - math.Cos(t*math.Pi)) / 2)
				al = .15 + .75*e
			}
			p.Shadow(r, radius, 0, 0, 26, 2, glow.Alpha(.45*al))
			ring(p, r, 0, radius, 1, glow.Alpha(.5*al))
		})
	}
	card.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if waiting {
			al := float32(.8)
			if !still {
				if g.shown() {
					p.AnimationFrameRate(ringFPS)
				}
				t := float64(p.Now().UnixMilli()%1600) / 1600
				al = .2 + .7*float32((1+math.Cos(t*2*math.Pi))/2)
			}
			ring(p, r, 3, radius+3, 2, k.Orange.Alpha(al))
		}
		if s.link.over == a.ID {
			ring(p, r, 3, radius+3, 3, k.Accent)
		} else if g.linkOK[a.ID] {
			ring(p, r, 3, radius+3, 1.5, k.Accent.Alpha(.45))
		}
		if selected {
			ring(p, r, 2, radius+2, 2, k.Accent)
		} else if isHit {
			ring(p, r, 3, radius+3, 2, k.Accent)
		}
	})

	// Input: a click selects (the side panel), a double click opens the
	// conversation, a drag moves the card (a finger pans), a right click
	// opens the menu.
	if a.BgTask != "" && a.Activity != "" {
		card.Tooltip(a.Activity) // its last line of output
	}
	g.cardInput(card, n)
	menu := func(mn *ui.Menu) { g.s.menuLive = true; g.menuItems(mn, n, a) }
	if !plan {
		card.PopoverMenu(menu, nui.ContextLook(c))
	}

	card.Children(func() {
		layer := ui.Column(c).Fill().Clip().Radius(radius)
		op := g.lodIn
		if off || plan || a.Draft {
			op *= .55
		}
		if a.Ended { // a sub-agent or background task that is over: faint
			op *= .5
		}
		asleep := nui.Sleeping(*a)
		if asleep { // asleep: grey, with its moon (card.go)
			op *= .6
		}
		if op < 1 {
			layer.Opacity(op)
		}
		layer.Children(func() { g.layer(n, a, pend, off) })
		if asleep && g.lod != LodFar {
			fs := g.fz(11, 13, 16)
			nui.Icon(c, "moon", fs).TextColor(k.Text3).Absolute().Right(fs * .8).Bottom(fs * .6).Tooltip(nui.AsleepText(*a))
		}
		g.bubble(a) // card.go: "Approve?", "Blocked", "Conflict"
		if !plan && !sub && (hovered || selected) && g.lod != LodFar && !s.drag.moved && s.link.from == "" && g.canDraft() && !IsAdvisor(a) && a.BgTask == "" {
			g.addUnderButton(n, a)
		}
		showActs := !plan && (hovered || s.menuOpen == a.ID) && g.lod != LodFar && !(s.drag.moved) && !(g.lod == LodMid && sub) && !g.p.Phone
		if showActs && s.link.from == "" {
			g.actions(n, a, menu)
		}
		linking := s.link.from == a.ID
		if linking || !plan && s.link.from == "" && g.lod != LodFar && !s.drag.moved && (hovered || selected || s.menuOpen == a.ID) && g.canLink(n, a) {
			g.linkHandle(n, a)
		}
	})
}

// layer is the card's content at the zoom's level of detail.
func (g *gview) layer(n *Node, a *client.Agent, pend int, off bool) {
	c, k := g.c, g.k
	sub := n.Kind == KindSub
	st := string(a.Status)
	if a.Background {
		st = string(client.StatusRunning)
	}
	if pend > 0 {
		st = "waiting"
	}
	stCol := statusColor(k, st)
	if off {
		stCol = k.Gray
	}
	tName, tSm, tBody, tXs := g.fz(11, 14, 17), g.fz(11, 12, 14), g.fz(11, 13, 15), g.fz(11, 11, 13)
	tLogo := min(80, g.fz(14, 24, 24))
	px, py, gap := min(14, 14/g.kq), min(12, 12/g.kq), min(6, 6/g.kq)
	if sub {
		px, py, gap = min(10, 10/g.kq), min(8, 8/g.kq), min(2, 2/g.kq)
	}
	// Zoomed out near the mid level, the text holds its smallest readable
	// size and so takes more of the card: closer lines and slimmer pills
	// keep the three lines inside the same box. They close in step with
	// the zoom (tightOf), so nothing jumps at tightBelow.
	g.tight = g.lod == LodNormal && g.kq < tightBelow
	defer func() { g.tight = false }()
	if g.tight {
		t := g.tightOf()
		py, gap = 7+5*t, 2+4*t
		if sub {
			py, gap = 3+5*t, 2*t
		}
	}
	switch g.lod {
	case LodFar:
		ui.Box(c).Fill().Center().Padding(6).Children(func() {
			if sub {
				d := g.fz(6, 12, 10)
				nui.Dot(c, stCol, d)
			} else {
				g.markDot(a, tLogo, st, off)
			}
		})
		if g.multi() && !sub {
			sz := min(28, 8/g.kq)
			kit.Fill(ui.Box(c).Absolute().Left(n.W*.08).Top((n.H-sz)/2).Size(sz, sz), machineColor(k, g.machines.of(a).slot), sz/2)
		}
		return
	case LodMid:
		ui.Row(c).Fill().Padding(py, px).Gap(tName * .55).AlignItems(ui.Center).Children(func() {
			if sub {
				nui.Dot(c, stCol, tSm*.55)
				g.name(a, true, tSm, true)
				return
			}
			g.markDot(a, tLogo, st, off)
			g.name(a, false, tName, true)
		})
		return
	}
	near := g.lod == LodNear
	var meta []string
	if near {
		if pend > 0 {
			meta = append(meta, nui.T("{0} pending", pend))
		}
		meta = append(meta, money(a.CostUSD), tokens(a.TokensIn+a.TokensOut)+" tokens")
		if t := nui.AgoText(a.Updated); t != "" {
			meta = append(meta, t)
		}
	}
	activity := func() string {
		switch {
		case a.Planned:
			return nui.T("Planned: not started yet")
		case a.Draft && a.Activity == client.NotLaunchedYet:
			return nui.T(client.NotLaunchedYet)
		case a.BgTask != "":
			return bgLine(a, g.now)
		case off:
			return nui.T("Offline, reconnecting")
		case sub && pend > 0 && !near:
			return nui.T("Awaiting approval · {0}", pend)
		case a.Asleep:
			return nui.AsleepText(*a)
		case a.Background:
			return nui.T("Running in the background")
		case a.Activity != "":
			return ShortPaths(a.Activity)
		}
		return stateWord(string(a.Status))
	}
	col := ui.Column(c).Fill().Padding(py, px).Gap(gap)
	if sub {
		col.Justify(ui.Center)
	}
	col.Children(func() {
		if sub {
			ui.Row(c).Gap(tSm * .5).AlignItems(ui.Center).MinWidth(0).Children(func() {
				nui.Dot(c, stCol, tSm*.55)
				g.name(a, true, tSm, true)
				if near {
					g.statusTag(a, tSm)
				}
			})
			ui.Text(c, activity()).FontSize(tXs).TextColor(k.Text2).SingleLine().MinWidth(0)
			if near && a.BgTask == "" { // a background task has no cost of its own
				ui.Text(c, strings.Join(meta, " · ")).FontSize(tXs).TextColor(k.Text3).SingleLine().FontFeatures("tnum")
			}
			if a.Mode == "bypass" {
				ui.Box(c).Absolute().Right(8).Top(-9).Children(func() { g.bypass(a, tSm) })
			}
			return
		}
		ui.Row(c).Gap(tName * .55).AlignItems(ui.Center).MinWidth(0).Children(func() {
			nui.Mark(c, a.Icon, a.ProgramName, tLogo)
			g.name(a, false, tName, true)
			g.histCount(a, tXs)
			g.statusTag(a, tSm)
		})
		ui.Row(c).Gap(tSm * .5).AlignItems(ui.Center).MinWidth(0).Children(func() {
			line := modelLine(a, g.w, true)
			if n.Kind == KindAdvisor {
				line = g.advisorLine(a)
				nui.Icon(c, "suggest", tSm).TextColor(k.Text3).Shrink(0).Tooltip(nui.T("Advisor"))
			}
			ui.Text(c, line).FontSize(tSm).TextColor(k.Text2).SingleLine().Grow(1).MinWidth(0).Shrink(1)
			if g.multi() {
				m := g.machines.of(a)
				ui.Row(c).Gap(tSm * .4).AlignItems(ui.Center).Shrink(0).MaxWidth(n.W * .45).Tooltip(m.name).Children(func() {
					kit.Fill(ui.Box(c).Size(tSm*.65, tSm*.65), machineColor(k, m.slot), 2)
					ui.Text(c, clipName(m.name)).FontSize(tSm).TextColor(k.Text2).SingleLine().Shrink(1)
				})
			}
			if a.Mode == "bypass" {
				g.bypass(a, tSm)
			}
		})
		t := ui.Text(c, activity()).FontSize(tBody).TextColor(k.Text2).SingleLine().MinWidth(0)
		if off {
			t.TextColor(k.Text3)
		}
		if a.Planned {
			t.Tooltip(nui.T(client.NotStartedYet))
		} else if a.Activity != "" {
			t.Tooltip(a.Activity)
		}
		if near {
			kit.Well(c, ui.Box(c), nui.RBtn).Padding(tXs*.3, tXs*.7).Shrink(0).Children(func() {
				if m, ok := g.lastMsg[a.ID]; ok {
					ui.RichText(c,
						ui.Span{Text: nameOf(g.w, m.From) + " → " + nameOf(g.w, m.To), Weight: 600, Color: k.Text, Size: tXs},
						ui.Span{Text: "：" + m.Text, Color: k.Text2, Size: tXs}).FontSize(tXs).MaxLines(2).LineHeight(1.35)
				} else {
					ui.Text(c, nui.T("No messages yet")).FontSize(tXs).TextColor(k.Text3)
				}
			})
			ui.Row(c).MinWidth(0).Children(func() {
				rest := meta
				if pend > 0 && len(meta) > 0 {
					ui.Text(c, meta[0]).FontSize(tXs).FontWeight(600).TextColor(k.OrangeFG).SingleLine().Shrink(0)
					rest = meta[1:]
					if len(rest) > 0 {
						ui.Text(c, "·").FontSize(tXs).TextColor(k.Text3).Padding(0, 4).Shrink(0) // a lone " · " loses its spaces
					}
				}
				ui.Text(c, strings.Join(rest, " · ")).FontSize(tXs).TextColor(k.Text3).SingleLine().MinWidth(0).FontFeatures("tnum")
			})
		}
	})
}
