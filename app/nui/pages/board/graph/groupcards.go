package graph

import (
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The cards that stand for several agents or none: a folded tree or
// region, the "+N sub-agents" chip, a workflow with no run.

// groupVM is what a region's or a tree's card or head says.
type groupVM struct {
	key, title, status, task string
	mark                     nui.StateKind
	run, wait, errs          int
	approvals, agents        int
	cost, recent             string
	badges                   string // its workflow's marks, joined
	drafts                   string // the drafts to launch, joined
	hit, pinned              bool
	quiet                    bool // nobody of it works
}

// group is group key's, followed; it keeps the last one while it goes.
func (g *gview) group(key string) *ui.Memo[groupVM] {
	var last groupVM
	return ui.NewMemo(func() groupVM {
		gr := g.s.lay.Get().GroupByKey[key]
		if gr == nil {
			return last
		}
		f := g.f()
		v := groupVM{key: key, title: gr.Title, status: gr.Status, task: gr.TaskID, mark: nui.MarkOfStatus(client.Status(gr.Status)), approvals: gr.Approvals,
			agents: started(gr.Agents), recent: nui.AgoText(recentOf(gr.Agents)), hit: g.hitSet.Get()[baseKey(key)],
			pinned: slices.Contains(CurrentPrefs(g.p.App).PinTop, baseKey(key)), quiet: len(gr.Agents) > 0}
		if gr.Cost > 0 || gr.Level == "tree" {
			v.cost = money(gr.Cost)
		}
		for _, a := range gr.Agents {
			v.mark = max(v.mark, g.p.App.MarkOf(*a)) // the most urgent among its agents
			v.quiet = v.quiet && IdleMember(*a) && f.approvals[a.ID] == 0
		}
		for _, a := range working(gr.Agents) {
			switch {
			case a.Shown() == client.StatusWaiting:
				v.wait++
			case a.Status == client.StatusError:
				v.errs++
			case a.Status == client.StatusRunning || a.Status == client.StatusStarting:
				v.run++
			}
		}
		if t := findTask(g.w(), gr.TaskID); t != nil {
			v.badges = strings.Join(t.Badges, " ")
		}
		if gr.TaskID != "" && g.canDraft() {
			v.drafts = strings.Join(client.DraftsOfTask(g.w(), gr.TaskID), " ")
		}
		last = v
		return v
	})
}

// counts are how many of a group work, wait and failed.
func (g *gview) counts(v *ui.Memo[groupVM], fs func() float32) {
	k := g.k
	ui.Show(func() bool { x := v.Get(); return x.run+x.wait+x.errs > 0 }, func() {
		ui.Row().Style(style.Gap(times(fs, .6)), style.NoShrink(true), style.Align(style.Center)).Children(func() {
			for _, x := range []struct {
				n   func() int
				col style.Color
				tip string
			}{{func() int { return v.Get().run }, k.Green, "Running"}, {func() int { return v.Get().wait }, k.Orange, "Waiting for approval"},
				{func() int { return v.Get().errs }, k.Red, "Error"}} {
				ui.Show(func() bool { return x.n() > 0 }, func() {
					ui.Row().Style(style.Gap(times(fs, .3)), style.Align(style.Center)).Tooltip(nui.T(x.tip)).Children(func() {
						dot(x.col, times(fs, .6))
						ui.Text(func() string { return itoa(x.n()) }).Style(style.FontSize(fs), style.TextColor(k.Text2), style.FontFeatures("tnum"))
					})
				})
			}
		})
	})
}

// dot is a round dot as large as size says, followed.
func dot(col style.Color, size func() float32) {
	kit.Fill(ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)), col, 999)
}

// wfBadge marks a tree run by a workflow (its kind's icon).
func (g *gview) wfBadge(v *ui.Memo[groupVM], fs func() float32) {
	ui.DynamicOn(func() string { return v.Get().badges }, func(badges string) {
		if badges == "" {
			return
		}
		kit.Well(ui.Row().Style(style.Gap(3), style.Height(g.pillH(fs)), style.Padding(sides(fs, .5))), 999).Style(style.Align(style.Center), style.NoShrink(true)).Children(func() {
			for _, b := range strings.Fields(badges) {
				icon(badgeIcon(b), fs, g.k.Text2)
			}
		})
	})
}

func badgeIcon(b string) string {
	switch b {
	case "loop":
		return "loop"
	case "trigger":
		return "bolt"
	case "watch":
		return "eye"
	}
	return "schedule"
}

// summary is a folded tree: status, agents, pending approvals, cost.
func (g *gview) summary(id string, n *ui.Memo[Node]) {
	k := g.k
	v := g.group(ui.Untrack(n.Get).Sum)
	rim := style.BoxShadow{Y: 1, Color: k.GlassHighlight, Inset: true}
	b := kit.Frost(ui.ButtonBase().Style(fill), nui.RStrip).
		Style(style.Direction(style.Vertical), style.Align(style.Stretch), style.Justify(style.Start), style.Shadow(rim, style.BoxShadow{Y: 2, Blur: 12, Color: k.AccentGlow}),
			style.Hover(style.Shadow(rim, style.BoxShadow{Y: 8, Blur: 32, Color: k.GlassShadow}, style.BoxShadow{Spread: 3, Color: k.AccentGlow}))).
		Label(func() string { return v.Get().title }).Tooltip(nui.T("Expand the tree"))
	b.DrawOver(func(p *ui.Painter, r ui.Rect) {
		switch x := v.Peek(); {
		case x.hit:
			ring(p, r, 3, nui.RStrip+3, 2, k.Accent)
		case x.status == "waiting":
			ring(p, r, 3, nui.RStrip+3, 2, k.Orange)
		}
	})
	repaints(b, func() { v.Get() })
	tName, tSm := g.tName(), g.tSm()
	title := func() {
		mark(func() nui.StateKind { return v.Get().mark }, times(tName, .55))
		ui.Text(func() string { return v.Get().title }).Style(one, style.FontSize(tName), style.FontWeight(600), style.TextColor(k.Text), style.Shrink(1), style.Grow(1))
	}
	b.Children(func() {
		ui.DynamicOn(g.lod.Get, func(lod Lod) {
			if lod <= LodMid {
				ui.Row().Style(fill, style.Padding(func() style.Edges {
					p := g.cardPad(false)()
					if lod == LodFar {
						p.Left, p.Right = style.Pad(6).Left, style.Pad(6).Right
					}
					return p
				}), style.Gap(times(tName, .55)), style.Align(style.Center), ui.LiveOpacity(g.lodIn)).Children(func() {
					title()
					if lod == LodMid {
						g.counts(v, tSm)
					}
				})
				return
			}
			ui.Column().Style(fill, style.Padding(g.cardPad(false)), style.Gap(func() float32 {
				if g.tight() {
					return 2 + 4*g.tightOf()
				}
				return 6
			}), ui.LiveOpacity(g.lodIn)).Children(func() {
				ui.Row().Style(style.Gap(times(tName, .55)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
					title()
					g.wfBadge(v, tSm)
				})
				ui.Row().Children(func() {
					g.pillOf(func() pillVM {
						x := v.Get()
						if x.approvals > 0 {
							return waitingPill(x.approvals)
						}
						tone := map[string]nui.Tone{"running": nui.ToneOK, "waiting": nui.ToneWarn, "error": nui.ToneError}[x.status]
						return pillVM{text: stateWord(x.status), tone: tone}
					}, tSm)
				})
				ui.Text(func() string {
					x := v.Get()
					parts := []string{nui.AgentsText(x.agents), x.cost}
					if x.recent != "" {
						parts = append(parts, x.recent)
					}
					return strings.Join(parts, " · ")
				}).Style(style.FontSize(g.tXs()), style.TextColor(k.Text3), style.SingleLine(true))
			})
		})
	})
	b.OnClick(func() {
		if !g.dragged() {
			g.fold("g:"+baseKey(v.Peek().key), true)
		}
	})
	g.foldedHead(b, id, ui.Untrack(n.Get).Sum)
}

var regionIcons = map[GroupBy]string{ByProject: "folder", ByDevice: "cpu", ByVendor: "sparkle", ByStatus: "list.bullet"}

func (g *gview) regionIcon() string {
	if i, ok := regionIcons[CurrentPrefs(g.p.App).GroupBy]; ok {
		return i
	}
	return "folder"
}

// strip is a folded region: one title strip.
func (g *gview) strip(n *ui.Memo[Node]) {
	k := g.k
	key := ui.Untrack(n.Get).Sum
	v := g.group(key)
	fs := g.fz(11, nui.FS, 17)
	b := nui.Glass(ui.ButtonBase().Style(fill, style.Padding(0, 16), style.Gap(8), style.Radius(nui.RStrip), style.Justify(style.Start), style.Align(style.Center)))
	b.Style(style.Hover(style.Shadow(style.BoxShadow{Y: 8, Blur: 32, Color: k.GlassShadow}, style.BoxShadow{Spread: 3, Color: k.AccentGlow}))).
		Label(func() string { return v.Get().title }).Tooltip(nui.T("Expand the region")).Children(func() {
		icon("chevron.right", times(fs, .9), k.Text3)
		icon(g.regionIcon, times(fs, 1.05), k.Text3)
		ui.Text(func() string { return v.Get().title }).Style(one, style.FontSize(fs), style.FontWeight(600), style.TextColor(k.Text), style.Shrink(1))
		ui.Text(func() string { return nui.AgentsText(v.Get().agents) }).Style(style.FontSize(fs), style.TextColor(k.Text3), style.SingleLine(true), style.NoShrink(true))
		g.counts(v, times(fs, .92))
		ui.Box().Style(style.Grow(1))
		ui.Text(func() string { return v.Get().cost }).Style(style.FontSize(fs), style.TextColor(k.Text3), style.FontFeatures("tnum"), style.NoShrink(true))
	}).OnClick(func() {
		if !g.dragged() {
			g.fold("g:"+key, true)
		}
	})
	g.foldedHead(b, ui.Untrack(n.Get).ID, key)
}

// foldedHead: a folded group is its own head.
func (g *gview) foldedHead(b ui.Element, id, key string) {
	if g.p.Phone {
		g.panOnly(b, id)
		return
	}
	g.groupHead(b, key)
}

// wfVM is what a workflow's card says.
type wfVM struct{ title, icon, line string }

// wfCard is a schedule or trigger with no run now.
func (g *gview) wfCard(n *ui.Memo[Node]) {
	k := g.k
	v := ui.NewMemo(func() wfVM {
		for _, f := range g.w().Workflows {
			if f.ID != n.Get().Wf {
				continue
			}
			v := wfVM{title: f.Title, icon: "schedule"}
			if len(f.Badges) > 0 {
				v.icon = badgeIcon(f.Badges[0])
			}
			var parts []string
			if f.Cron != "" {
				parts = append(parts, f.Cron)
			}
			if f.Paused {
				parts = append(parts, nui.T("Paused"))
			}
			v.line = strings.Join(parts, " · ")
			return v
		}
		return wfVM{icon: "schedule"}
	})
	name := func() string { return v.Get().icon }
	tName := g.tName()
	card := kit.Fill(ui.Column().Style(fill), k.FrostBG, nui.RStrip).Style(style.BorderWidth(1), style.BorderColor(k.Dash), style.BorderStyle(style.Dashed),
		style.Shadow(style.BoxShadow{Y: 1, Color: k.GlassHighlight, Inset: true})).Tooltip(func() string { return v.Get().title })
	card.Children(func() {
		ui.Show(func() bool { return g.lod.Get() == LodFar }, func() {
			ui.Box().Style(fill, style.Align(style.Center), style.Justify(style.Center)).Children(func() { icon(name, g.tLogo(), k.Text3) })
		}, func() {
			ui.Column().Style(fill, style.Padding(func() style.Edges { return style.Pad(min(12, 12/g.kq.Get()), min(14, 14/g.kq.Get())) }), style.Gap(8), style.Justify(style.Center)).Children(func() {
				ui.Row().Style(style.Gap(times(tName, .55)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
					icon(name, times(tName, 1.15), k.Text3)
					ui.Text(func() string { return v.Get().title }).Style(one, style.FontSize(tName), style.FontWeight(600), style.TextColor(k.Text), style.Shrink(1))
				})
				ui.Show(func() bool { return g.lod.Get() >= LodNormal && v.Get().line != "" }, func() {
					ui.Text(func() string { return v.Get().line }).Style(style.FontSize(g.tSm()), style.TextColor(k.Text2), style.SingleLine(true))
				})
			})
		})
	})
}

// chip is "+N sub-agents" (or "+N earlier rounds"). It stays inside its
// layout box at every zoom — never over the card above — with its icon
// and words centred: where the words would not fit the box, it says
// "+N", and at the far level it is a plain pill.
func (g *gview) chip(n *ui.Memo[Node]) {
	k := g.k
	label := func() string {
		switch n := n.Get(); {
		case n.Rounds != "":
			return nui.T("{0} earlier rounds", n.Hidden)
		case n.Finished:
			return nui.T("{0} finished", n.Hidden)
		case n.Hidden == 1:
			return nui.T("1 sub-agent")
		default:
			return nui.T("{0} sub-agents", n.Hidden)
		}
	}
	// The words at their readable size, but never taller than the box
	// and the gap under it allow (a chip is its parent's last child: at
	// least the sub-agents' gap of 10 is free below), nor wider. It hangs
	// from its top, so it never reaches the card above.
	//
	// The whole label, never cut: the chip is as wide as its words (it
	// may grow right, into the gap before the next column, as it is a
	// leaf); where they don't fit even so, or would be too small to
	// read, it says "+N".
	type size struct {
		w, h, fs float32
		short    bool
	}
	want := g.fz(11, 11, 13)
	fit := ui.NewMemo(func() size {
		n := n.Get()
		z := size{w: n.W, h: min(n.H+10, max(n.H, want()*2))}
		z.fs = min(want(), z.h*.5)
		if z.fs*g.kq.Get() < 7 {
			z.short = true
			return z
		}
		need := z.fs*3.3 + textWidth(g.p.App, label(), z.fs, 600)
		if z.short = need > n.W+56; !z.short {
			z.w = max(n.W, need)
		}
		return z
	})
	fs := func() float32 { return fit.Get().fs }
	b := nui.Glass(ui.ButtonBase().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(func() float32 { return fit.Get().w }), style.Height(func() float32 { return fit.Get().h }),
		style.Radius(999))).Style(style.Shadow(style.BoxShadow{Y: 2, Blur: 8, Color: k.GlassShadow}), style.TextColor(k.Text2), style.Hover(style.TextColor(k.AccentInk))).
		Label(label).Tooltip(func() string {
		if n.Get().Rounds != "" {
			return nui.T("Show earlier rounds")
		}
		return nui.T("Show sub-agents")
	})
	b.Children(func() {
		ui.Show(func() bool { return g.lod.Get() != LodFar }, func() {
			ui.Row().Style(style.Gap(times(fs, .3)), style.Align(style.Center)).Children(func() {
				icon("plus", fs)
				ui.Text(func() string {
					if fit.Get().short {
						return itoa(n.Get().Hidden)
					}
					return label()
				}).Style(style.FontSize(fs), style.FontWeight(600), style.NoWrap(true), style.LineHeight(1), style.NoShrink(true))
			})
		})
	})
	b.OnClick(func() {
		if g.dragged() {
			return
		}
		if n := n.Get(); n.Rounds != "" {
			g.fold("l:"+n.Rounds, true)
		} else {
			g.fold("a:"+n.Parent, true)
		}
	})
	g.panOnly(b, ui.Untrack(n.Get).ID)
}

// textWidth measures a line of text at a size and weight, shaped by the
// system's text engine at that size (the cards lay their text out in
// world units, and the system font tracks small sizes wider); kept for
// the next times.
func textWidth(a *nui.App, text string, fs float32, weight int) float32 {
	st := pageStateOf(a)
	key := text + "|" + itoa(int(math.Round(float64(fs)*100))) + "|" + itoa(weight)
	w, ok := st.widths[key]
	if !ok {
		if len(st.widths) > 4096 {
			st.widths = map[string]float32{}
		}
		for _, gl := range ui.Shape(text, ui.Font{Size: fs, Weight: weight}) {
			w = max(w, gl.X+gl.Advance)
		}
		w = w*1.02 + 1
		st.widths[key] = w
	}
	return w
}
