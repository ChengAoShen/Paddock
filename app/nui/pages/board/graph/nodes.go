package graph

// The graph's cards (canvas_nodes.tsx): agents in four levels of detail
// (far — logo and status; mid — and name; normal — and model, one line of
// activity; near — and the last message, pending count, cost). The folded
// trees and regions and the other small cards are in groupcards.go.
//
// One level shows at a time: when the zoom crosses a threshold the card
// shows the new level alone (the web crossfades both, and their text
// overlaps for a moment).
//
// A card is made once and kept while it is near the view: what it says is
// a value derived from the workspace (cardVM), which its parts follow, so
// that an agent's change touches its own card alone.

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// cardKey is a card, and what decides its parts: it is made anew when that
// changes.
type cardKey struct {
	id                 string
	kind               NodeKind
	planned, draft, bg bool
}

var fill = style.Of(style.Width(style.Fill), style.Height(style.Fill))

// cards are the cards near the view.
func (g *gview) cards() {
	s := g.s
	keys := ui.NewMemoFunc(func() []cardKey {
		var out []cardKey
		for _, n := range g.cull.Get().Nodes {
			c := cardKey{id: n.ID, kind: n.Kind}
			if a := n.Agent; a != nil {
				c.planned, c.draft, c.bg = a.Planned, a.Draft, a.BgTask != ""
			}
			out = append(out, c)
		}
		return out
	}, slices.Equal)
	ui.For(keys, func(c cardKey) string { return c.id }, func(c cardKey) {
		n := g.node(c.id)
		box := g.at(c.id, 0, 0).Style(style.Width(func() float32 { return g.pos(c.id)[2] }), style.Height(func() float32 { return g.pos(c.id)[3] }),
			ui.LiveOpacity(func() float32 { return g.dim(c.id, n.Get()) }),
			style.When(func() bool { return g.lifted.Get()[c.id] }, style.ZIndex(zLifted)))
		s.rows[c.id] = box
		ui.OnCleanup(func() {
			if s.rows[c.id] == box {
				delete(s.rows, c.id)
			}
		})
		box.Children(func() {
			switch c.kind {
			case KindSummary:
				g.summary(c.id, n)
			case KindStrip:
				g.strip(n)
			case KindChip:
				g.chip(n)
			case KindWf:
				g.wfCard(n)
			default:
				g.agentCard(c, n)
			}
		})
	})
}

// node is a card's node without its place, followed by what it says: it
// keeps the last one while the card goes.
func (g *gview) node(id string) *ui.Memo[Node] {
	var last Node
	return ui.NewMemoFunc(func() Node {
		if n := g.s.lay.Get().ByID[id]; n != nil {
			last = *n
			last.X, last.Y, last.IsNew = 0, 0, false
		}
		return last
	}, func(a, b Node) bool {
		x, y := a.Agent, b.Agent
		a.Agent, b.Agent = nil, nil
		return a == b && reflect.DeepEqual(x, y)
	})
}

// dim is a card's opacity: fading in, and faint where the search or the
// filters do not find it, or the line drawn may not end.
func (g *gview) dim(id string, n Node) float32 {
	hit, any := false, len(g.hitSet.Get()) > 0
	switch {
	case !any:
	case n.Agent != nil:
		hit = g.hitSet.Get()[n.Agent.ID]
	case n.Sum != "":
		hit = g.hitSet.Get()[baseKey(n.Sum)]
	}
	op := float32(1)
	from := g.s.link.Get().from
	if any && !hit || n.Ghost || from != "" && (n.Agent == nil || n.Agent.ID != from && !g.linkOK.Get()[n.Agent.ID]) {
		op = .32
	}
	g.s.tick.Get()
	if t0, ok := g.s.fade[id]; ok {
		op *= min(1, float32(g.now().Sub(t0))/float32(glide))
	}
	return op
}

// ring draws an outline around a card (CSS outline with an offset).
func ring(p *ui.Painter, r ui.Rect, off, radius, width float32, col style.Color) {
	o := off + width/2
	p.Border(ui.Rect{X: r.X - o, Y: r.Y - o, W: r.W + 2*o, H: r.H + 2*o}, col, width, radius+o)
}

// repaints draws el again when what reads reads changes.
func repaints(el ui.Element, reads func()) {
	ui.Effect(func() {
		reads()
		el.Repaint()
	})
}

// pillVM is a pill: its words, tone and tooltip; no words, no pill.
type pillVM struct {
	text string
	tone nui.Tone
	tip  string
}

// cardVM is what an agent's card says.
type cardVM struct {
	name, icon, program       string
	line, activity, tip       string
	mark                      nui.StateKind
	status                    pillVM
	machine                   string // named when the work spans several
	slot                      int
	running, waiting          bool // its glow, its ring
	failed, asleep, off, over bool
	bypass                    string // the bypass mark's tooltip
	unread                    bool
	history                   int
	pend                      int
	meta                      string
	msgHead, msgText          string // the last message
	notice                    string // what needs the person
	needs                     int    // how many things do
}

func (g *gview) cardVM(n Node) cardVM {
	a := n.Agent
	if a == nil {
		return cardVM{}
	}
	w, f, lod := g.w(), g.f(), g.lod.Get()
	sub, near := n.Kind == KindSub, lod == LodNear
	m, unread := f.machines.of(a), g.p.App.Unread(a.ID)
	v := cardVM{icon: a.Icon, program: a.ProgramName, off: !m.online, pend: f.approvals[a.ID], failed: a.Status == client.StatusError,
		asleep: nui.Sleeping(*a), over: a.Ended, unread: unread, history: len(f.hist[a.ID]), tip: a.Activity}
	v.running = (a.Status == client.StatusRunning || a.Status == client.StatusStarting) && !v.off
	v.waiting = (v.pend > 0 || a.Status == client.StatusWaiting) && !v.off
	v.name = CardName(*a)
	if sub {
		v.name = clipName(a.Name)
	} else if gr := g.s.lay.Get().GroupByKey["t:"+a.TaskID]; gr != nil && gr.Solo && gr.Title != "" && a.Role != client.RoleAdvisor {
		// The card is the tree: it carries the task's title, not "Lead".
		v.name = gr.Title
	}
	v.line = modelLine(a, w, true)
	if n.Kind == KindAdvisor {
		v.line = g.advisorLine(a)
	}
	if g.multi() {
		v.machine, v.slot = m.name, m.slot
	}
	v.mark = stateMark(a, v.pend, v.off, unread)
	v.status = g.statusTag(a)
	if a.Mode == "bypass" {
		v.bypass = bypassTip(a)
	}
	if a.Planned {
		v.tip = nui.T(client.NotStartedYet)
	}
	switch {
	case a.Planned:
		v.activity = nui.T("Planned: not started yet")
	case a.Draft && a.Activity == client.NotLaunchedYet:
		v.activity = nui.T(client.NotLaunchedYet)
	case a.BgTask != "":
		v.activity = bgLine(a, time.Now())
	case v.off:
		v.activity = nui.T("Offline, reconnecting")
	case sub && v.pend > 0 && !near:
		v.activity = nui.T("Awaiting approval · {0}", v.pend)
	case a.Asleep:
		v.activity = nui.AsleepText(*a)
	case a.Background:
		v.activity = nui.T("Running in the background")
	case a.Activity != "":
		v.activity = nui.ShortPaths(a.Activity)
	default:
		v.activity = stateWord(string(a.Status))
	}
	if near {
		meta := []string{money(a.CostUSD), tokens(a.TokensIn+a.TokensOut) + " tokens"}
		if t := nui.AgoText(a.Updated); t != "" {
			meta = append(meta, t)
		}
		v.meta = strings.Join(meta, " · ")
		if msg, ok := f.lastMsg[a.ID]; ok {
			v.msgHead, v.msgText = nameOf(w, msg.From)+" → "+nameOf(w, msg.To), msg.Text
		}
	}
	if items := f.attn[a.ID]; len(items) > 0 && lod != LodFar {
		v.notice, v.needs = nui.AttentionLabel(items[0]), len(items)
		if len(items) > 1 {
			v.notice = nui.T("Needs your attention · {0}", len(items))
		}
	}
	return v
}

func (g *gview) agentCard(c cardKey, n *ui.Memo[Node]) {
	k, s, id := g.k, g.s, c.id
	vm := ui.NewMemo(func() cardVM { return g.cardVM(n.Get()) })
	sub, advisor := c.kind == KindSub, c.kind == KindAdvisor
	radius := float32(nui.RStrip)
	if sub {
		radius = nui.RTile
	}
	border := func() style.Color {
		switch v := vm.Get(); {
		case v.failed:
			return k.Red.Alpha(.55)
		case v.asleep, advisor: // a muted outline: an advisor advises, it does not work
			return k.Dash
		case c.kind == KindLead:
			return k.AccentLine
		}
		return k.FrostBorder
	}
	shadow := func() []style.BoxShadow {
		rim, deep := style.BoxShadow{Y: 1, Color: k.GlassHighlight, Inset: true}, style.BoxShadow{Y: 8, Blur: 32, Color: k.GlassShadow}
		switch {
		case g.selected.Is(id):
			return []style.BoxShadow{rim, deep, {Spread: 6, Color: k.AccentGlow}}
		case g.lifted.Get()[id]:
			return []style.BoxShadow{rim, deep, {Y: 12, Blur: 40, Color: k.GlassShadow}}
		case g.overIs.Is(id):
			return []style.BoxShadow{rim, deep, {Spread: 3, Color: k.AccentGlow}}
		}
		return []style.BoxShadow{rim, {Y: 2, Blur: 12, Color: k.AccentGlow}}
	}
	card := kit.Fill(ui.Column().Style(fill), k.FrostBG, radius).Style(style.BorderWidth(1), style.BorderColor(border), style.Shadow(shadow)).
		Label(func() string { return CardName(*n.Get().Agent) })
	if c.planned || c.draft {
		card.Style(style.BorderStyle(style.Dashed)) // a draft is dashed as a planned teammate is (drafts.go)
	} else {
		card.Style(style.When(func() bool { return vm.Get().off }, style.BorderStyle(style.Dashed)))
	}
	card.Draw(func(p *ui.Painter, r ui.Rect) {
		v := vm.Peek()
		if !v.running {
			return
		}
		al := float32(.6)
		if g.moves(p, glowFPS) {
			t := float64(p.Now().UnixMilli()%6400) / 3200 // 0..2, alternate
			if t > 1 {
				t = 2 - t
			}
			al = .15 + .75*float32((1-math.Cos(t*math.Pi))/2)
		}
		glow := vendorColor(k, v.icon)
		p.Shadow(r, radius, 0, 0, 26, 2, glow.Alpha(.45*al))
		ring(p, r, 0, radius, 1, glow.Alpha(.5*al))
	})
	type rings struct{ waiting, over, ok, selected, hit bool }
	drawn := ui.NewMemo(func() rings {
		return rings{vm.Get().waiting, s.link.Get().over == id, g.linkOK.Get()[id], g.selected.Is(id), g.hitSet.Get()[id]}
	})
	card.DrawOver(func(p *ui.Painter, r ui.Rect) {
		d := drawn.Peek()
		if d.waiting {
			al := float32(.8)
			if g.moves(p, ringFPS) {
				t := float64(p.Now().UnixMilli()%1600) / 1600
				al = .2 + .7*float32((1+math.Cos(t*2*math.Pi))/2)
			}
			ring(p, r, 3, radius+3, 2, k.Orange.Alpha(al))
		}
		if d.over {
			ring(p, r, 3, radius+3, 3, k.Accent)
		} else if d.ok {
			ring(p, r, 3, radius+3, 1.5, k.Accent.Alpha(.45))
		}
		if d.selected {
			ring(p, r, 2, radius+2, 2, k.Accent)
		} else if d.hit {
			ring(p, r, 3, radius+3, 2, k.Accent)
		}
	})
	repaints(card, func() { vm.Get(); drawn.Get() })
	if c.bg {
		card.Tooltip(func() string { return vm.Get().tip }) // its last line of output
	}
	g.cardInput(card, id, n)
	menu := func(m *nui.Menu) { g.menuItems(m, id) }
	if !c.planned {
		nui.ContextMenu(card, menu)
	}

	card.Children(func() {
		ui.Column().Style(fill, style.Overflow(style.Clip), style.Radius(radius), ui.LiveOpacity(func() float32 {
			v, op := vm.Get(), g.lodIn.Get()
			if v.off || c.planned || c.draft {
				op *= .55
			}
			if v.over { // a sub-agent or background task that is over: faint
				op *= .5
			}
			if v.asleep { // asleep: grey
				op *= .6
			}
			return op
		})).Children(func() {
			ui.DynamicOn(g.lod.Get, func(lod Lod) {
				switch {
				case lod == LodFar:
					g.farLayer(sub, n, vm)
				case lod == LodMid:
					g.midLayer(id, sub, vm)
				case sub:
					g.subLayer(id, c, vm, lod == LodNear)
				default:
					g.fullLayer(id, c, n, vm, lod == LodNear)
				}
			})
		})
		if c.planned {
			return
		}
		menuOpen := ui.NewSignal(false)
		still := func() bool { return !s.drag.Get().moved && s.link.Get().from == "" && g.lod.Get() != LodFar }
		over := func() bool { return g.overIs.Is(id) || menuOpen.Get() }
		if !sub && !advisor {
			ui.Show(func() bool { return still() && (g.overIs.Is(id) || g.selected.Is(id)) && g.canDraft() }, func() { g.addUnderButton(id, n) })
		}
		if !g.p.Phone {
			ui.Show(func() bool { return still() && over() && !(sub && g.lod.Get() == LodMid) }, func() { g.actions(c, menu, menuOpen) })
		}
		ui.Show(func() bool {
			return s.link.Get().from == id || still() && (over() || g.selected.Is(id)) && g.canLink(n.Get())
		}, func() { g.linkHandle(id, n) })
	})
}

// tight: zoomed out near the mid level, the text holds its smallest
// readable size and so takes more of the card: closer lines and slimmer
// pills keep the three lines inside the same box. Followed.
func (g *gview) tight() bool { return g.lod.Get() == LodNormal && g.kq.Get() < tightBelow }

// tightOf is how far the zoom is from midBelow (0) to tightBelow (1): the
// lines close in step with it, so nothing jumps at tightBelow.
func (g *gview) tightOf() float32 { return min(1, max(0, (g.kq.Get()-midBelow)/(tightBelow-midBelow))) }

// The type of a card, held readable at any zoom.
func (g *gview) tName() func() float32 { return g.fz(11, 14, 17) }
func (g *gview) tSm() func() float32   { return g.fz(11, 12, 14) }
func (g *gview) tBody() func() float32 { return g.fz(11, 13, 15) }
func (g *gview) tXs() func() float32   { return g.fz(11, 11, 13) }

// tLogo is a card's logo.
func (g *gview) tLogo() func() float32 {
	f := g.fz(14, 24, 24)
	return func() float32 { return min(80, f()) }
}

// cardPad and cardGap are the room inside a card and between its lines.
func (g *gview) cardPad(sub bool) func() style.Edges {
	return func() style.Edges {
		kq := g.kq.Get()
		px, py := min(14, 14/kq), min(12, 12/kq)
		if sub {
			px, py = min(10, 10/kq), min(8, 8/kq)
		}
		if g.tight() {
			py = 7 + 5*g.tightOf()
			if sub {
				py = 3 + 5*g.tightOf()
			}
		}
		return style.Pad(py, px)
	}
}

func (g *gview) cardGap(sub bool) func() float32 {
	return func() float32 {
		switch {
		case g.tight() && sub:
			return 2 * g.tightOf()
		case g.tight():
			return 2 + 4*g.tightOf()
		case sub:
			return min(2, 2/g.kq.Get())
		}
		return min(6, 6/g.kq.Get())
	}
}

// one is a line of text that is cut where it does not fit.
var one = style.Of(style.SingleLine(true), style.MinWidth(0))

func (g *gview) farLayer(sub bool, n *ui.Memo[Node], vm *ui.Memo[cardVM]) {
	ui.Box().Style(fill, style.Align(style.Center), style.Justify(style.Center), style.Padding(6)).Children(func() {
		if sub {
			mark(func() nui.StateKind { return vm.Get().mark }, g.fz(6, 12, 10))
			return
		}
		g.markDot(vm, g.tLogo())
	})
	if sub {
		return
	}
	size := func() float32 { return min(28, 8/g.kq.Get()) }
	ui.Show(func() bool { return vm.Get().machine != "" }, func() {
		kit.Fill(ui.Box().Style(style.Position(style.Absolute), style.Left(func() float32 { return n.Get().W * .08 }), style.Top(func() float32 { return (n.Get().H - size()) / 2 }),
			style.Width(size), style.Height(size)), func() style.Color { return machineColor(g.k, vm.Get().slot) }, 14)
	})
}

func (g *gview) midLayer(id string, sub bool, vm *ui.Memo[cardVM]) {
	ui.Row().Style(fill, style.Padding(g.cardPad(sub)), style.Gap(times(g.tName(), .55)), style.Align(style.Center)).Children(func() {
		if sub {
			mark(func() nui.StateKind { return vm.Get().mark }, times(g.tSm(), .55))
			g.name(id, vm, g.tSm())
			g.notice(id, vm, g.tXs(), times(g.tSm(), 1.25), always)
			return
		}
		g.markDot(vm, g.tLogo())
		g.name(id, vm, g.tName())
		g.notice(id, vm, g.tSm(), g.pillH(g.tSm()), always)
	})
}

// subLayer is a sub-agent's or a background task's card.
func (g *gview) subLayer(id string, c cardKey, vm *ui.Memo[cardVM], near bool) {
	k := g.k
	ui.Column().Style(fill, style.Padding(g.cardPad(true)), style.Gap(g.cardGap(true)), style.Justify(style.Center)).Children(func() {
		ui.Row().Style(style.Gap(times(g.tSm(), .5)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			mark(func() nui.StateKind { return vm.Get().mark }, times(g.tSm(), .55))
			g.name(id, vm, g.tSm())
			if near {
				g.pillOf(func() pillVM { return vm.Get().status }, g.tSm())
			}
			g.notice(id, vm, g.tXs(), times(g.tSm(), 1.25), func() bool { return !near })
		})
		ui.Text(func() string { return vm.Get().activity }).Style(one, style.FontSize(g.tXs()), style.TextColor(k.Text2))
		if near && !c.bg { // a background task has no cost of its own
			ui.Text(func() string {
				if v := vm.Get(); v.pend > 0 {
					return nui.T("{0} pending", v.pend) + " · " + v.meta
				}
				return vm.Get().meta
			}).Style(one, style.FontSize(g.tXs()), style.TextColor(k.Text3), style.FontFeatures("tnum"))
		}
		ui.Box().Style(style.Position(style.Absolute), style.Right(8), style.Top(-9)).Children(func() { g.bypass(id, vm, g.tSm()) })
	})
}

// fullLayer is an agent's card at the normal and the near level.
func (g *gview) fullLayer(id string, c cardKey, n *ui.Memo[Node], vm *ui.Memo[cardVM], near bool) {
	k := g.k
	tName, tSm, tXs := g.tName(), g.tSm(), g.tXs()
	ui.Column().Style(fill, style.Padding(g.cardPad(false)), style.Gap(g.cardGap(false))).Children(func() {
		ui.Row().Style(style.Gap(times(tName, .55)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			g.logo(vm, g.tLogo())
			g.name(id, vm, tName)
			g.histCount(vm, tXs)
			ui.Show(func() bool { return vm.Get().unread }, func() {
				mark(func() nui.StateKind { return nui.MarkUnread }, times(tSm, .6))
			})
			g.pillOf(func() pillVM { return vm.Get().status }, tSm)
			g.notice(id, vm, tSm, g.pillH(tSm), g.tight)
		})
		ui.Row().Style(style.Gap(times(tSm, .5)), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			if c.kind == KindAdvisor {
				g.tip(icon("suggest", tSm, k.Text3), words(nui.T("Advisor")))
			}
			ui.Text(func() string { return vm.Get().line }).Style(one, style.FontSize(tSm), style.TextColor(k.Text2), style.Grow(1), style.Shrink(1))
			ui.Show(func() bool { return vm.Get().machine != "" }, func() {
				g.tip(ui.Row().Style(style.Gap(times(tSm, .4)), style.Align(style.Center), style.NoShrink(true), style.MaxWidth(func() float32 { return n.Get().W * .45 })),
					func() string { return vm.Get().machine }).Children(func() {
					kit.Fill(ui.Box().Style(style.Width(times(tSm, .65)), style.Height(times(tSm, .65))), func() style.Color { return machineColor(k, vm.Get().slot) }, 2)
					ui.Text(func() string { return clipName(vm.Get().machine) }).Style(style.FontSize(tSm), style.TextColor(k.Text2), style.SingleLine(true), style.Shrink(1))
				})
			})
			g.bypass(id, vm, tSm)
		})
		doing := ui.Text(func() string { return vm.Get().activity }).Style(one, style.FontSize(g.tBody()), style.TextColor(func() style.Color {
			if vm.Get().off {
				return k.Text3
			}
			return k.Text2
		}))
		if c.planned { // no hover card (which says it whole) for one not started
			doing.Tooltip(func() string { return vm.Get().tip })
		}
		if !near {
			return
		}
		kit.Well(ui.Box(), nui.RBtn).Style(style.Padding(func() style.Edges { return style.Pad(tXs()*.3, tXs()*.7) }), style.NoShrink(true)).Children(func() {
			ui.Show(func() bool { return vm.Get().msgHead != "" }, func() {
				ui.RichText(func() {
					ui.Text(func() string { return vm.Get().msgHead }).Style(style.FontWeight(600), style.TextColor(k.Text), style.FontSize(tXs))
					ui.Text(func() string { return "：" + vm.Get().msgText }).Style(style.TextColor(k.Text2), style.FontSize(tXs))
				}).Style(style.FontSize(tXs), style.MaxLines(2), style.LineHeight(1.35))
			}, func() {
				ui.Text(nui.T("No messages yet")).Style(style.FontSize(tXs), style.TextColor(k.Text3))
			})
		})
		ui.Row().Style(style.MinWidth(0)).Children(func() {
			ui.Show(func() bool { return vm.Get().pend > 0 }, func() {
				ui.Text(func() string { return nui.T("{0} pending", vm.Get().pend) }).Style(style.FontSize(tXs), style.FontWeight(600), style.TextColor(k.OrangeFG), style.SingleLine(true), style.NoShrink(true))
				ui.Text("·").Style(style.FontSize(tXs), style.TextColor(k.Text3), style.Padding(0, 4), style.NoShrink(true)) // a lone " · " loses its spaces
			})
			ui.Text(func() string { return vm.Get().meta }).Style(one, style.FontSize(tXs), style.TextColor(k.Text3), style.FontFeatures("tnum"))
		})
	})
}

// recentOf is when one of agents last moved.
func recentOf(agents []*client.Agent) (t time.Time) {
	for _, a := range agents {
		if a.Updated.After(t) {
			t = a.Updated
		}
	}
	return t
}
