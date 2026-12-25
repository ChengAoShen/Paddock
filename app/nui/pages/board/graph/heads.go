package graph

import (
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// ── Heads ──

func (g *gview) headButton(name string, label func() string, size func() float32) ui.Element {
	k := g.k
	side := times(size, 1.8)
	return ui.ButtonBase().Style(style.Height(side), style.MinWidth(side), style.Padding(sides(size, .3)), style.Radius(6), style.TextColor(k.Text2),
		style.Hover(style.Background(k.Hover), style.TextColor(k.Text))).Label(label).Tooltip(label).Children(func() { icon(name, size) })
}

func words(s string) func() string { return func() string { return s } }

// pinButton pins a group to the top, or lets go; it shows on a group
// pinned, and under the pointer.
func (g *gview) pinButton(v *ui.Memo[groupVM], hovered *ui.Signal[bool], size func() float32) {
	key := baseKey(v.Peek().key)
	ui.Show(func() bool { return hovered.Get() || v.Get().pinned }, func() {
		ui.DynamicOn(func() bool { return v.Get().pinned }, func(on bool) {
			if !on {
				g.headButton("pin", words(nui.T("Pin to top")), size).OnClick(func() { g.act("pin", key) })
				return
			}
			b := ui.ButtonBase().Style(style.Height(times(size, 1.8)), style.MinWidth(times(size, 1.8)), style.Padding(sides(size, .3)), style.Radius(6), style.TextColor(g.k.AccentInk),
				style.Hover(style.Background(g.k.Hover))).Label(nui.T("Unpin")).Tooltip(nui.T("Unpin"))
			b.Children(func() { scaled(size, 16, func() { nui.IconFill("pin", 16) }) }).OnClick(func() { g.act("pin", key) })
		})
	})
}

// launchButton starts every draft of a tree, the lead first (drafts.go);
// before the hover buttons, which would push it away.
func (g *gview) launchButton(v *ui.Memo[groupVM]) {
	ui.Show(func() bool { return v.Get().drafts != "" && g.lod.Get() >= LodNormal }, func() {
		nui.Btn(nui.T("Launch"), "play", nui.BtnPrimary, nui.BtnXs).Style(style.NoShrink(true)).Tooltip(nui.T("Start the drafts of this tree")).
			OnClick(func() { g.launchDrafts(strings.Fields(v.Peek().drafts)) })
	})
}

// groupHead has a head move its group, on a computer, and gives it its menu.
func (g *gview) groupHead(head ui.Element, key string) {
	if !g.p.Phone {
		g.dragGroup(head, key)
		nui.ContextMenu(head, func(m *nui.Menu) { g.headMenu(m, key) })
	}
}

// headRing rings a head the search found.
func headRing(e ui.Element, v *ui.Memo[groupVM]) {
	e.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if v.Peek().hit {
			ring(p, r, 0, nui.RBtn, 2, nui.Tok().Accent)
		}
	})
	repaints(e, func() { v.Get() })
}

// regionHead is a region's glass head; it stays in view under the
// toolbar while any of its region is (sticky).
func (g *gview) regionHead(key string) {
	k, s := g.k, g.s
	v := g.group(key)
	fs := g.fz(13, 15, 20)
	small := times(fs, .85)
	h := times(fs, 2.15)
	var inner ui.Element
	type place struct {
		x, y       float32
		stuck, out bool
	}
	at := ui.NewMemo(func() place {
		r, view := g.pos("G"+key), s.view.Get()
		stickTop := float32(72)
		if g.p.Phone {
			stickTop = 12
		}
		top, left := (stickTop-view.ty)/view.k, (8-view.tx)/view.k
		var hw float32
		if inner.Valid() {
			hw = inner.Size().Get().Width
		}
		// Stuck by its own top, not the region's: zoomed out, a head is
		// taller than the 40 it sits over, and measured from the region it
		// ended above the line below, where the test below dropped it.
		natural := r[1] + 40 - h()
		dy := max(0, min(top-natural, r[3]-48/view.k))
		dx := max(0, min(left-r[0], r[2]-hw-32))
		return place{x: r[0] + 16 + dx, y: natural + dy, stuck: dy > .5 || dx > .5,
			// Never under the toolbar: a head whose region scrolled away
			// goes with it.
			out: view.ty+(natural+dy)*view.k < stickTop-0.5}
	})
	room := func() float32 { return max(1, g.pos("G" + key)[2]-32) }
	hovered := ui.NewSignal(false)
	atWorld(ui.Row(), func() (float32, float32) { p := at.Get(); return p.x, p.y }).
		Style(style.Width(room), style.Height(h), style.ZIndex(zRegionHead)).Hidden(func() bool { return at.Get().out }).Children(func() {
		// A row as wide as its content, never wider than its region.
		nui.Glass(ui.Row().Ref(&inner).Style(style.Height(h), style.Padding(func() style.Edges { return style.Pad(0, fs()*.3, 0, fs()*.55) }), style.Gap(times(fs, .55)), style.Radius(nui.RBtn), style.Align(style.Center),
			style.MaxWidth(room), style.NoShrink(true), style.Overflow(style.Clip))).
			Style(style.When(func() bool { return at.Get().stuck }, style.Background(k.FrostBG.Over(k.SheetBG)))).OnHover(hovered.Set)
		// The heads kept are those shown.
		ui.Watch(func() bool { return at.Get().out }, func(out, _ bool) {
			if out {
				delete(s.heads, key)
			} else {
				s.heads[key] = inner
			}
		})
		ui.OnCleanup(func() { delete(s.heads, key) })
		g.groupHead(inner, key)
		headRing(inner, v)
		inner.Children(func() {
			g.headButton("chevron.down", words(nui.T("Collapse the region")), times(fs, .8)).OnClick(func() { g.foldRegion(key, at.Peek().stuck) })
			icon(g.regionIcon, times(fs, .95), k.Text3)
			// A project with nobody at work stays where it is, greyed:
			// its agents are its own, never moved to a region apart.
			ui.Text(func() string { return v.Get().title }).Style(one, style.FontSize(fs), style.FontWeight(600), style.Shrink(1), style.TextColor(func() style.Color {
				if v.Get().quiet {
					return k.Text3
				}
				return k.Text
			}))
			quiet := style.Of(style.FontSize(small), style.TextColor(k.Text3), style.SingleLine(true), style.NoShrink(true))
			ui.Show(func() bool { return v.Get().quiet && g.lod.Get() != LodFar }, func() { ui.Text(nui.T("Nobody at work")).Style(quiet) })
			if pid := strings.TrimPrefix(baseKey(key), "p:"); strings.HasPrefix(key, "p:") {
				ui.Show(func() bool { return g.canNew() && g.lod.Get() != LodFar }, func() {
					// the "＋ New" menu, making things in this project (newmenu.go)
					b := g.headButton("plus", func() string { return nui.T("New in {0}", v.Get().title) }, small)
					b.OnClick(func() { g.openNew(newWhere{kind: "region", project: pid}, b.Bounds()) })
				})
			}
			g.machineInfo(key, small)
			ui.Show(func() bool { return g.lod.Get() != LodFar }, func() { ui.Text(func() string { return nui.AgentsText(v.Get().agents) }).Style(quiet) })
			ui.Show(func() bool { return g.lod.Get() >= LodNormal }, func() {
				g.counts(v, small)
				ui.Show(func() bool { return v.Get().cost != "" }, func() {
					ui.Text(func() string { return v.Get().cost }).Style(quiet, style.FontFeatures("tnum"))
				})
			})
			g.launchButton(v)
			g.pinButton(v, hovered, small)
			g.moreButton(inner, key, hovered, small)
		})
	})
}

// machineVM is what a machine region's head says of it.
type machineVM struct {
	on      bool // the regions are machines
	os      string
	slot    int
	online  bool
	loadMem string
}

// machineInfo is a machine region's head: system, online state, load.
func (g *gview) machineInfo(key string, fs func() float32) {
	k := g.k
	at := func() machineVM {
		gr := g.s.lay.Get().GroupByKey[key]
		if CurrentPrefs(g.p.App).GroupBy != ByDevice || gr == nil || len(gr.Agents) == 0 {
			return machineVM{}
		}
		m := g.f().machines.of(gr.Agents[0])
		v := machineVM{on: true, slot: m.slot, online: m.online}
		if d := m.dev; d != nil {
			v.os = d.OS
			var parts []string
			if m.online && d.Load > 0 {
				parts = append(parts, "CPU "+pct(d.Load))
			}
			if m.online && d.Mem > 0 {
				parts = append(parts, nui.T("Memory {0}", pct(d.Mem)))
			}
			v.loadMem = strings.Join(parts, " · ")
		}
		return v
	}
	ui.DynamicOn(at, func(v machineVM) {
		if !v.on {
			return
		}
		kit.Fill(ui.Box().Style(style.Width(8), style.Height(8)), machineColor(k, v.slot), 2).Style(style.NoShrink(true))
		ui.Show(func() bool { return g.lod.Get() != LodFar }, func() {
			text := func(s string, col style.Color) {
				if s != "" {
					ui.Text(s).Style(style.FontSize(fs), style.TextColor(col), style.SingleLine(true), style.NoShrink(true))
				}
			}
			text(v.os, k.Text3)
			ui.Row().Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if v.online {
					dot(k.Green, times(fs, .6))
					text(nui.T("Online"), k.GreenFG)
				} else {
					dot(k.Gray, times(fs, .6))
					text(nui.T("Offline, reconnecting"), k.Text3)
				}
			})
			text(v.loadMem, k.Text3)
		})
	})
}

func pct(v float64) string { return itoa(int(math.Round(v*100))) + "%" }

// treeHead is a tree's title over it, with its counts.
func (g *gview) treeHead(key string) {
	k := g.k
	v := g.group(key)
	fs := g.fz(12, 13, 18)
	h := times(fs, 2.15)
	hovered := ui.NewSignal(false)
	room := func() float32 { return g.pos("G" + key)[2] + 8 }
	atWorld(ui.Row(), func() (float32, float32) { r := g.pos("G" + key); return r[0] - 4, r[1] + 34 - 4 - h() }).
		Style(style.Width(room), style.Height(h), style.ZIndex(zTreeHead)).Children(func() {
		inner := ui.Row().Style(style.Height(h), style.Padding(func() style.Edges { return style.Pad(0, fs()*.2, 0, fs()*.45) }), style.Gap(times(fs, .55)), style.Radius(nui.RBtn), style.Align(style.Center),
			style.MaxWidth(room), style.Shrink(1), style.MinWidth(0), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(style.Transparent),
			style.When(hovered, style.Background(k.GlassBG), style.BorderColor(k.GlassBorder), style.Shadow(style.BoxShadow{Y: 8, Blur: 32, Color: k.GlassShadow}))).OnHover(hovered.Set)
		g.groupHead(inner, key)
		headRing(inner, v)
		inner.Children(func() {
			title := func() string { return v.Get().title }
			mark(func() nui.StateKind { return v.Get().mark }, times(fs, .5))
			ui.Text(title).Style(one, style.FontSize(fs), style.FontWeight(600), style.TextColor(k.Text), style.Shrink(1)).Tooltip(title)
			ui.Show(func() bool { return g.lod.Get() >= LodNormal }, func() {
				g.wfBadge(v, times(fs, .8))
				g.counts(v, times(fs, .85))
				ui.DynamicOn(func() int { return v.Get().approvals }, func(n int) {
					if n > 0 {
						pill(waitingPill(n), times(fs, .8), times(fs, .8*1.8))
					}
				})
			})
			g.launchButton(v)
			g.pinButton(v, hovered, fs)
			g.moreButton(inner, key, hovered, fs)
			ui.Show(hovered, func() {
				g.headButton("minus", words(nui.T("Collapse the tree")), times(fs, .9)).OnClick(func() { g.fold("g:"+baseKey(key), false) })
			})
		})
	})
}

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
