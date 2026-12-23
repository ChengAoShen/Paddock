package graph

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// ── Heads ──

func (g *gview) headButton(icon, label string, size float32, on bool) ui.Element {
	c, k := g.c, g.k
	b := ui.ButtonBase(g.c).Height(size*1.8).MinWidth(size*1.8).Padding(0, size*.3).Radius(6).Center().TextColor(k.Text2).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	if on {
		b.TextColor(k.AccentInk)
	}
	return b.Children(func() {
		if on {
			nui.IconFill(c, icon, size)
		} else {
			nui.Icon(c, icon, size)
		}
	})
}

// regionHead is a region's glass head; it stays in view under the
// toolbar while any of its region is (sticky).
func (g *gview) regionHead(gr *Group) {
	c, k, s := g.c, g.k, g.s
	r := g.pos("G"+gr.Key, [4]float32{gr.X, gr.Y, gr.W, gr.H})
	fs := g.fz(13, 15, 20)
	h := fs * 2.15
	v := s.v
	stickTop := float32(72)
	switch {
	case g.p.Phone:
		stickTop = 12
	}
	top, left := (stickTop-v.ty)/v.k, (8-v.tx)/v.k
	hw := s.headW[gr.Key]
	// Stuck by its own top, not the region's: zoomed out, a head is
	// taller than the 40 it sits over, and measured from the region it
	// ended above the line below, where the test below dropped it.
	natural := r[1] + 40 - h
	dy := max(0, min(top-natural, r[3]-48/v.k))
	dx := max(0, min(left-r[0], r[2]-hw-32))
	stuck := dy > .5 || dx > .5
	pinned := slices.Contains(CurrentPrefs(g.p.App).PinTop, baseKey(gr.Key))
	// Never under the toolbar: a head whose region scrolled away goes
	// with it.
	if v.ty+(r[1]+40-h+dy)*v.k < stickTop-0.5 {
		return
	}
	head := g.place(ui.Row(c.Key("rh:"+gr.Key)), r[0]+16+dx, r[1]+40-h+dy, max(1, r[2]-32), h)
	head.Children(func() {
		// A row as wide as its content, never wider than its region.
		inner := nui.Glass(c, ui.Row(c).Height(h).Padding(0, fs*.3, 0, fs*.55).Gap(fs*.55).Radius(nui.RBtn).AlignItems(ui.Center).
			MaxWidth(r[2]-32).Shrink(0).Clip())
		if stuck {
			inner.Background(k.FrostBG.Over(k.SheetBG)).Shadow(0, 8, 32, 0, k.GlassShadow)
		}
		if g.hitSet[baseKey(gr.Key)] {
			inner.DrawOver(func(p *ui.Painter, rr ui.Rect) { ring(p, rr, 0, nui.RBtn, 2, k.Accent) })
		}
		hovered := inner.Hovered()
		if b := inner.Bounds(); b.W > 0 {
			s.headW[gr.Key] = b.W / v.k
			s.heads[gr.Key] = b
		}
		inner.Children(func() {
			if g.headButton("chevron.down", nui.T("Collapse the region"), fs*.8, false).Clicked() {
				setFold(g.p.App, "g:"+gr.Key, false)
			}
			// A project with nobody at work stays where it is, greyed:
			// its agents are its own, never moved to a region apart.
			quiet := len(gr.Agents) > 0
			for _, a := range gr.Agents {
				if !IdleMember(*a) || g.approvals[a.ID] > 0 {
					quiet = false
					break
				}
			}
			title := k.Text
			if quiet {
				title = k.Text3
			}
			nui.Icon(c, regionIcon(g.p.App), fs*.95).TextColor(k.Text3)
			ui.Text(c, gr.Title).FontSize(fs).FontWeight(600).TextColor(title).SingleLine().MinWidth(0).Shrink(1)
			if quiet && g.lod != LodFar {
				ui.Text(c, nui.T("Nobody at work")).FontSize(fs * .85).TextColor(k.Text3).SingleLine().Shrink(0)
			}
			if pid := strings.TrimPrefix(baseKey(gr.Key), "p:"); strings.HasPrefix(gr.Key, "p:") && g.canNew() && g.lod != LodFar {
				// the "＋ New" menu, making things in this project (newmenu.go)
				label := nui.T("New in {0}", gr.Title)
				if b := g.headButton("plus", label, fs*.85, false); b.Clicked() {
					hb := b.Bounds()
					g.openNew(newWhere{kind: "region", project: pid}, hb.X-s.rootB.X, hb.Y+hb.H+4-s.rootB.Y)
				}
			}
			if CurrentPrefs(g.p.App).GroupBy == ByDevice && len(gr.Agents) > 0 {
				g.machineInfo(g.machines.of(gr.Agents[0]), fs*.85)
			}
			if g.lod != LodFar {
				ui.Text(c, nui.AgentsText(started(gr.Agents))).FontSize(fs * .85).TextColor(k.Text3).SingleLine().Shrink(0)
			}
			if g.lod >= LodNormal {
				g.counts(gr, fs*.85)
				if gr.Cost > 0 {
					ui.Text(c, money(gr.Cost)).FontSize(fs * .85).TextColor(k.Text3).FontFeatures("tnum").Shrink(0)
				}
			}
			if ds := g.treeDrafts(gr); len(ds) > 0 && g.lod >= LodNormal {
				// before the hover buttons, which would push it away (drafts.go): every draft of the tree, the lead first
				b := nui.Btn(c, nui.T("Launch"), "play", nui.BtnPrimary, nui.BtnXs).Shrink(0).Tooltip(nui.T("Start the drafts of this tree"))
				if b.Clicked() {
					g.launchDrafts(ds)
				}
			}
			if hovered || pinned {
				label := nui.T("Pin to top")
				if pinned {
					label = nui.T("Unpin")
				}
				if g.headButton("pin", label, fs*.85, pinned).Clicked() {
					g.act("pin", baseKey(gr.Key))
				}
			}
		})
	})
}

// machineInfo is a machine region's head: system, online state, load.
func (g *gview) machineInfo(m machine, fs float32) {
	c, k := g.c, g.k
	kit.Fill(ui.Box(c).Size(8, 8), machineColor(k, m.slot), 2).Shrink(0)
	if g.lod == LodFar {
		return
	}
	if m.dev != nil && m.dev.OS != "" {
		ui.Text(c, m.dev.OS).FontSize(fs).TextColor(k.Text3).SingleLine().Shrink(0)
	}
	col, word := k.Text3, nui.T("Offline, reconnecting")
	if m.online {
		col, word = k.GreenFG, nui.T("Online")
	}
	ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
		d := k.Gray
		if m.online {
			d = k.Green
		}
		nui.Dot(c, d, fs*.6)
		ui.Text(c, word).FontSize(fs).TextColor(col).SingleLine()
	})
	if d := m.dev; m.online && d != nil && (d.Load > 0 || d.Mem > 0) {
		var parts []string
		if d.Load > 0 {
			parts = append(parts, "CPU "+pct(d.Load))
		}
		if d.Mem > 0 {
			parts = append(parts, nui.T("Memory {0}", pct(d.Mem)))
		}
		ui.Text(c, strings.Join(parts, " · ")).FontSize(fs).TextColor(k.Text3).SingleLine().Shrink(0)
	}
}

func pct(v float64) string { return itoa(int(math.Round(v*100))) + "%" }

// treeHead is a tree's title over it, with its counts.
func (g *gview) treeHead(gr *Group) {
	c, k := g.c, g.k
	r := g.pos("G"+gr.Key, [4]float32{gr.X, gr.Y, gr.W, gr.H})
	fs := g.fz(12, 13, 18)
	h := fs * 2.15
	pinned := slices.Contains(CurrentPrefs(g.p.App).PinTop, baseKey(gr.Key))
	head := g.place(ui.Row(c.Key("th:"+gr.Key)), r[0]-4, r[1]+34-4-h, r[2]+8, h)
	head.Children(func() {
		inner := ui.Row(c).Height(h).Padding(0, fs*.2, 0, fs*.45).Gap(fs * .55).Radius(nui.RBtn).AlignItems(ui.Center).MaxWidth(r[2] + 8).Shrink(1).MinWidth(0).Clip()
		hovered := inner.Hovered()
		if hovered {
			nui.Glass(c, inner)
		}
		if g.hitSet[baseKey(gr.Key)] {
			inner.DrawOver(func(p *ui.Painter, rr ui.Rect) { ring(p, rr, 0, nui.RBtn, 2, k.Accent) })
		}
		inner.Children(func() {
			nui.StateMark(c, g.groupMark(gr), fs*.5)
			ui.Text(c, gr.Title).FontSize(fs).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1).Tooltip(gr.Title)
			if g.lod >= LodNormal {
				g.wfBadge(gr.TaskID, fs*.8)
				g.counts(gr, fs*.85)
				if gr.Approvals > 0 {
					pill(c, nui.T("Awaiting approval · {0}", gr.Approvals), nui.ToneWarn, fs*.8)
				}
			}
			if ds := g.treeDrafts(gr); len(ds) > 0 && g.lod >= LodNormal {
				// every draft of the tree, the lead first (drafts.go); before
				// the hover buttons, which would push it away
				b := nui.Btn(c, nui.T("Launch"), "play", nui.BtnPrimary, nui.BtnXs).Shrink(0).Tooltip(nui.T("Start the drafts of this tree"))
				if b.Clicked() {
					g.launchDrafts(ds)
				}
			}
			if hovered || pinned {
				label := nui.T("Pin to top")
				if pinned {
					label = nui.T("Unpin")
				}
				if g.headButton("pin", label, fs, pinned).Clicked() {
					g.act("pin", baseKey(gr.Key))
				}
			}
			if hovered && g.headButton("minus", nui.T("Collapse the tree"), fs*.9, false).Clicked() {
				setFold(g.p.App, "g:"+baseKey(gr.Key), false)
			}
		})
	})
}

// accentLine is theme.css's --accent-line.
func accentLine(k *nui.Tokens) ui.Color { return k.AccentLine }

// started counts the agents that have a session: a planned teammate is
// drawn, but not counted.
func started(as []*client.Agent) int {
	n := 0
	for _, a := range as {
		if !a.Planned && !a.Draft && !IsAdvisor(a) {
			n++
		}
	}
	return n
}

// histCount is how many sessions held the place before (hand-off history,
// history.go), a small mark beside the name; nothing when none.
func (g *gview) histCount(a *client.Agent, fs float32) {
	c, k := g.c, g.k
	n := len(g.hist[a.ID])
	if n == 0 {
		return
	}
	ui.Row(c).Gap(fs * .3).AlignItems(ui.Center).Shrink(0).TextColor(k.Text3).Tooltip(nui.T("{0} earlier sessions in this place", n)).Children(func() {
		nui.Icon(c, "arrow.uturn.backward", fs)
		ui.Text(c, fmt.Sprint(n)).FontSize(fs).TextColor(k.Text3).FontFeatures("tnum")
	})
}
