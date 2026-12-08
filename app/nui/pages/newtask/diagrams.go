package newtask

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/workflows"
)

// The workflows' small diagrams on their cards (newtask.tsx MiniTree,
// the SVG minis drawn as paths) and the team the choices will plant, in
// the right column (TeamPreview, ChainPreview).

type pt struct{ x, y float32 }

// geom places a team's nodes in a box W wide: the root, its children,
// and for versions the merged result under them.
func geom(shape string, n int, W, rowH, pad float32) (root pt, kids []pt, merge *pt, H float32) {
	root = pt{W / 2, pad}
	kidsY := pad + rowH
	count := max(n, 1)
	if shape == kSolo {
		count = 2
	}
	span := min(W-2*pad, float32(count)*rowH*1.25)
	for i := 0; i < count; i++ {
		x := W / 2
		if count > 1 {
			x = W/2 - span/2 + span*float32(i)/float32(count-1)
		}
		kids = append(kids, pt{x, kidsY})
	}
	H = kidsY + pad
	if shape == kVariants {
		merge = &pt{W / 2, kidsY + rowH*0.85}
		H = merge.y + pad
	}
	return
}

// edge is the S curve from a down to b.
func edge(a, b pt) *ui.Path {
	m := (a.y + b.y) / 2
	return (&ui.Path{}).MoveTo(a.x, a.y).CubeTo(a.x, m, b.x, m, b.x, b.y)
}

// mini paints a diagram's shapes, in the box's coordinates (ox, oy).
type mini struct {
	p      *ui.Painter
	k      *nui.Tokens
	ox, oy float32
}

func (m mini) at(x, y float32) (float32, float32) { return m.ox + x, m.oy + y }

func (m mini) line(path *ui.Path, ghost bool) {
	if ghost {
		m.p.StrokePath(path.Dash(0, 3, 3), 1.5, m.k.Dash)
		return
	}
	m.p.StrokePath(path, 1.5, m.k.AccentLine)
}

func (m mini) seg(x1, y1, x2, y2 float32, ghost bool) {
	ax, ay := m.at(x1, y1)
	bx, by := m.at(x2, y2)
	m.line((&ui.Path{}).MoveTo(ax, ay).LineTo(bx, by), ghost)
}

func (m mini) curve(a, b pt, ghost bool) {
	ax, ay := m.at(a.x, a.y)
	bx, by := m.at(b.x, b.y)
	m.line(edge(pt{ax, ay}, pt{bx, by}), ghost)
}

// node classes of the SVG (.root, .kid, .ghost, .alt).
const (
	cRoot = iota
	cKid
	cGhost
	cAlt
)

func (m mini) circle(x, y, r float32, class int, color *ui.Color) {
	cx, cy := m.at(x, y)
	c := (&ui.Path{}).Circle(cx, cy, r)
	k := m.k
	switch {
	case color != nil:
		m.p.FillPath(c, *color)
		m.p.StrokePath(c, 1, *color)
	case class == cRoot:
		m.p.FillPath(c, k.Accent)
		m.p.StrokePath(c, 1, k.Accent)
	case class == cKid:
		m.p.FillPath(c, k.SegOn)
		m.p.StrokePath(c, 1.5, k.Accent)
	case class == cAlt:
		m.p.FillPath(c, k.SegOn)
		m.p.StrokePath(c, 1.5, k.Orange)
	default:
		m.p.StrokePath(c.Dash(0, 2, 2), 1, k.Dash)
	}
}

func rrect(x, y, w, h, r float32) *ui.Path {
	return ui.MustParsePath(fmt.Sprintf("M%g %g H%g A%g %g 0 0 1 %g %g V%g A%g %g 0 0 1 %g %g H%g A%g %g 0 0 1 %g %g V%g A%g %g 0 0 1 %g %g Z",
		x+r, y, x+w-r, r, r, x+w, y+r, y+h-r, r, r, x+w-r, y+h, x+r, r, r, x, y+h-r, y+r, r, r, x+r, y))
}

// chain is a row of nodes joined left to right (MiniChain).
func (m mini) chain(n int, y float32, alt, boxes, ghostLast bool) {
	xs := make([]float32, n)
	for i := range xs {
		xs[i] = 16 + 100*float32(i)/float32(n-1)
	}
	for i := 1; i < n; i++ {
		m.seg(xs[i-1]+7, y, xs[i]-8, y, ghostLast && i == n-1)
	}
	for i, x := range xs {
		if boxes {
			bx, by := m.at(x-8, y-6)
			r := rrect(bx, by, 16, 12, 3)
			if i == 0 {
				m.p.FillPath(r, m.k.Accent)
			} else {
				m.p.FillPath(r, m.k.SegOn)
				m.p.StrokePath(r, 1.5, m.k.Accent)
			}
			continue
		}
		class, r := cKid, float32(5)
		if i == 0 {
			class, r = cRoot, 6.5
		}
		if ghostLast && i == n-1 {
			class = cGhost
		} else if alt && i%2 == 1 {
			class = cAlt
		}
		m.circle(x, y, r, class, nil)
	}
}

// team is a small team tree at (ox, oy) of the box (MiniTeam).
func (m mini) team(shape string, n int, colors []ui.Color, ox, oy, W, rowH float32) {
	root, kids, merge, _ := geom(shape, min(n, 5), W, rowH, 8)
	t := mini{m.p, m.k, m.ox + ox, m.oy + oy}
	ghost := shape == kSolo
	for _, kd := range kids {
		t.curve(root, kd, ghost)
	}
	if merge != nil {
		for _, kd := range kids {
			t.curve(kd, *merge, true)
		}
	}
	for i, kd := range kids {
		if ghost {
			t.circle(kd.x, kd.y, 3.5, cGhost, nil)
		} else if i+1 < len(colors) {
			t.circle(kd.x, kd.y, 5, cKid, &colors[i+1])
		} else {
			t.circle(kd.x, kd.y, 5, cKid, nil)
		}
	}
	if merge != nil {
		cx, cy := t.at(merge.x, merge.y)
		r := rrect(cx-4.5, cy-4.5, 9, 9, 2)
		m.p.Transform(ui.Rotation(45), cx, cy, func() {
			m.p.FillPath(r, m.k.SegOn)
			m.p.StrokePath(r, 1.5, m.k.Green)
		})
	}
	if len(colors) > 0 {
		t.circle(root.x, root.y, 6.5, cRoot, &colors[0])
	} else {
		t.circle(root.x, root.y, 6.5, cRoot, nil)
	}
}

// miniHeight is a diagram's height (the SVG's viewBox).
func miniHeight(kind string, colors int) float32 {
	switch kind {
	case kSolo, kLeadWorkers, kVariants:
		_, _, _, h := geom(kind, min(miniN(kind, colors), 5), 132, 26, 8)
		return h
	}
	return 56
}

func miniN(kind string, colors int) int {
	switch {
	case kind == kSolo:
		return 2
	case colors > 0:
		return max(colors-1, 1)
	}
	return 3
}

// MiniTree draws the small diagram of a workflow card, 132 wide: colors
// are a saved template's agents' colors (nil: the accent).
func MiniTree(c *ui.Context, kind string, colors []ui.Color) ui.Element {
	k := nui.Tok(c)
	h := miniHeight(kind, len(colors))
	return ui.Box(c).Size(132, h).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		m := mini{p, k, r.X, r.Y}
		switch kind {
		case kLoop:
			m.chain(4, 30, false, false, true)
			a, b := m.at(112, 22)
			_, d := m.at(16, 22)
			c1, c2 := m.at(16, 6)
			m.line((&ui.Path{}).MoveTo(a, b).CubeTo(a, c2, c1, c2, c1, d), true)
		case kReview:
			m.chain(4, 30, true, false, false)
			a, b := m.at(16, 22)
			c1, c2 := m.at(49, 10)
			m.line((&ui.Path{}).MoveTo(a, b).CubeTo(a, c2, c1, c2, c1, b), true)
		case kPipeline:
			m.chain(4, 28, false, true, false)
		case kAdvised:
			// The executor, and beside it the advisor watching its work.
			m.seg(48, 28, 82, 28, true)
			m.circle(40, 28, 6.5, cRoot, nil)
			cx, cy := m.at(92, 28)
			p.StrokePath((&ui.Path{}).Circle(cx, cy, 9), 1.5, k.AccentLine)
			m.circle(92, 28, 5, cAlt, nil)
		case kSchedule:
			m.seg(6, 50, 126, 50, true)
			for i, x := range []float32{22, 66, 110} {
				g := i == 2
				m.seg(x, 50, x, 40, false)
				cls := cRoot
				if g {
					cls = cGhost
				}
				m.circle(x, 14, 5, cls, nil)
				m.seg(x, 19, x-9, 33, g)
				m.seg(x, 19, x+9, 33, g)
				kc := cKid
				if g {
					kc = cGhost
				}
				m.circle(x-9, 35, 3, kc, nil)
				m.circle(x+9, 35, 3, kc, nil)
			}
		case kTrigger:
			a, b := m.at(22, 18)
			bolt := (&ui.Path{}).MoveTo(a, b)
			for _, q := range [][2]float32{{15, 30}, {22, 30}, {17, 42}} {
				x, y := m.at(q[0], q[1])
				bolt.LineTo(x, y)
			}
			p.StrokePath(bolt.Join(ui.RoundJoin), 1.8, k.Orange)
			m.seg(32, 30, 48, 30, true)
			m.team(kLeadWorkers, 2, nil, 44, 6, 80, 30)
		case kWatch:
			cx, cy := m.at(66, 14)
			p.StrokePath((&ui.Path{}).Circle(cx, cy, 9), 1.5, k.AccentLine)
			m.circle(66, 14, 5, cRoot, nil)
			for i, x := range []float32{34, 66, 98} {
				m.curve(pt{66, 23}, pt{x, 42}, true)
				cls := cKid
				if i == 2 {
					cls = cGhost
				}
				m.circle(x, 44, 4, cls, nil)
			}
		default:
			m.team(kind, miniN(kind, len(colors)), colors, 0, 0, 132, 26)
		}
	})
}

// ── The preview of the right column ─────────────────────────

func programOf(w *client.Workspace, id string) *client.Program {
	for i := range w.Programs {
		if w.Programs[i].ID == id {
			return &w.Programs[i]
		}
	}
	return nil
}

func iconOf(w *client.Workspace, id string) string {
	if p := programOf(w, id); p != nil {
		return p.Icon
	}
	return ""
}

func nameOf(w *client.Workspace, id string) string {
	if p := programOf(w, id); p != nil {
		return p.Name
	}
	return id
}

// ghostBox is a dashed rounded square (.nt-ghost): a place for an agent.
func ghostBox(c *ui.Context) ui.Element {
	return ui.Box(c).Size(18, 18).Radius(6).Border(1.5, nui.Tok(c).Dash).BorderStyle(ui.BorderDashed).Shrink(0)
}

// teamPreview is the team the current choices will plant, each agent's
// mark at its place in the tree (TeamPreview).
func teamPreview(c *ui.Context, w *client.Workspace, shape string, members []client.Member) {
	k := nui.Tok(c)
	const W = 290
	kidsN := max(len(members)-1, 1)
	if shape == kSolo {
		kidsN = 2
	}
	root, kids, merge, H := geom(shape, kidsN, W, 76, 22)
	ghost := shape == kSolo
	below := func(p pt) pt { return pt{p.x, p.y + 26} }
	above := func(p pt, d float32) pt { return pt{p.x, p.y - d} }
	label := func(m client.Member, i int) string {
		if shape == kVariants && i > 0 {
			return nui.T("Version {0}", i)
		}
		if m.Role == "" {
			return nui.T("worker")
		}
		return nui.T(string(m.Role))
	}
	box := ui.Box(c).Size(W, H+14).Shrink(0)
	if ghost {
		box.Tooltip(nui.T("Its sub-agents show under it"))
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		m := mini{p, k, r.X, r.Y}
		if ghost || len(members) > 1 {
			d := float32(16)
			if ghost {
				d = 10
			}
			for _, kd := range kids {
				m.curve(below(root), above(kd, d), ghost)
			}
		}
		if merge != nil && len(members) > 1 {
			for _, kd := range kids {
				m.curve(below(kd), above(*merge, 8), true)
			}
		}
	}).Children(func() {
		node := func(key string, at pt, build func()) {
			ui.Column(c.Key(key)).Absolute().Left(at.x - 45).Top(at.y - 15).Width(90).Gap(3).AlignItems(ui.Center).Children(build)
		}
		nodeText := func(s string, big bool) {
			t := ui.Text(c, s).FontSize(nui.FSXs).TextColor(k.Text).SingleLine().MaxWidth(90)
			if big {
				t.FontWeight(600)
			} else {
				t.FontWeight(500)
			}
		}
		if len(members) > 0 {
			m0 := members[0]
			node("root", root, func() {
				nui.Mark(c, iconOf(w, m0.Program), nameOf(w, m0.Program), 30)
				nodeText(label(m0, 0), true)
			})
		}
		if ghost {
			for i, kd := range kids {
				node(fmt.Sprint("g", i), kd, func() { ghostBox(c).MarginTop(6) })
			}
		} else {
			for i, m := range members[1:] {
				if i >= len(kids) {
					break
				}
				node(fmt.Sprint("k", i), kids[i], func() {
					nui.Mark(c, iconOf(w, m.Program), nameOf(w, m.Program), 24)
					nodeText(label(m, i+1), false)
				})
			}
		}
		if merge != nil && len(members) > 1 {
			node("merge", *merge, func() {
				ui.Box(c).Size(22, 22).MarginTop(4).Radius(11).Background(k.GreenBG).Border(1, k.Green.Alpha(.45)).
					Center().TextColor(k.GreenFG).Children(func() { nui.Icon(c, "check", 11) })
				nui.Faint(c, nui.T("Best version")).SingleLine()
			})
		}
	})
}

// chainNode is a node of a chain preview: an agent (nil: a ghost) and
// its label; ghost nodes are faded.
type chainNode struct {
	m     *client.Member
	label string
	ghost bool
}

// chainPreview is a left-to-right chain of agents: a loop's rounds, a
// review loop's turns, a pipeline's stages (ChainPreview).
func chainPreview(c *ui.Context, w *client.Workspace, nodes []chainNode, loopBack, more string) {
	k := nui.Tok(c)
	ui.Column(c).Padding(18, 8, 10, 8).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Wrap().Justify(ui.Center).Gap(2).AlignItems(ui.Center).Children(func() {
			for i, n := range nodes {
				ui.Row(c.Key(i)).Gap(0).AlignItems(ui.Center).Children(func() {
					if i > 0 {
						col := k.AccentLine
						if n.ghost {
							col = k.Dash
						}
						nui.Icon(c, "arrow.right", 11).TextColor(col).MarginBottom(18)
					}
					col := ui.Column(c).Width(62).Gap(4).AlignItems(ui.Center)
					if n.ghost {
						col.Opacity(.45)
					}
					col.Children(func() {
						if n.m != nil {
							nui.Mark(c, iconOf(w, n.m.Program), n.m.Program, 24)
						} else {
							ghostBox(c).Margin(3)
						}
						ui.Text(c, n.label).FontSize(nui.FSXs).TextColor(k.Text).SingleLine().MaxWidth(62)
					})
				})
			}
		})
		if loopBack != "" || more != "" {
			ui.Row(c).Gap(5).Justify(ui.Center).MarginTop(4).TextColor(k.Text3).Children(func() {
				if loopBack != "" {
					nui.Icon(c, "loop", 11)
					nui.Faint(c, loopBack)
				} else {
					nui.Faint(c, more)
				}
			})
		}
	})
}

var scheme = regexp.MustCompile(`^https?://(www\.)?`)

// eventPill is the event over a schedule's, trigger's or watch's team
// (.nt-event).
func eventPill(c *ui.Context, icon, text string) {
	k := nui.Tok(c)
	ui.Row(c).Height(22).Padding(0, 9).Gap(5).Radius(999).Background(k.SegOn).Shadow(0, 1, 3, 0, k.SegOnShadow).
		MaxWidth(260).Shrink(0).TextColor(k.Text2).Children(func() {
		nui.Icon(c, icon, 13)
		ui.Text(c, text).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().MinWidth(0).Shrink(1)
	})
}

// preview is the right column's diagram of the chosen workflow.
func preview(c *ui.Context, w *client.Workspace, f *form, kind, team string) {
	at := func(i int) *client.Member {
		if i < len(f.members) {
			return &f.members[i]
		}
		return nil
	}
	upTo := func(until string) string {
		if n := atoi(f.maxRounds); n > 0 {
			return nui.T("up to {0} rounds", n)
		}
		return nui.T(until)
	}
	switch kind {
	case kAdvised:
		fillAdvisor(w, f)
		adv := client.Member{Program: f.adv.spec.Program}
		chainPreview(c, w, []chainNode{{at(0), nui.T("Executor"), false}, {&adv, nui.T("Advisor"), false}}, "", "")
	case kLoop:
		var nodes []chainNode
		for r := 1; r <= 3; r++ {
			nodes = append(nodes, chainNode{at(0), nui.T("Round {0}", r), r == 3})
		}
		chainPreview(c, w, nodes, upTo("until done"), "")
	case kReview:
		chainPreview(c, w, []chainNode{{at(0), nui.T("Implementer"), false}, {at(1), nui.T("Reviewer"), false},
			{at(0), nui.T("Fix"), true}}, upTo("until it passes"), "")
	case kPipeline:
		var nodes []chainNode
		for i, s := range f.stages {
			if i == 4 {
				break
			}
			var m *client.Member
			if len(s.Members) > 0 {
				m = &s.Members[0]
			}
			nodes = append(nodes, chainNode{m, s.Name, false})
		}
		more := ""
		if len(f.stages) > 4 {
			more = nui.T("+{0} more", len(f.stages)-4)
		}
		chainPreview(c, w, nodes, "", more)
	case kWatch:
		ui.Column(c).PaddingTop(12).AlignItems(ui.Center).Children(func() {
			text := workflows.TargetLabel(f.target)
			if r := scheme.ReplaceAllString(trim(f.ref), ""); r != "" {
				text = r
			}
			eventPill(c, "watch", text)
			ms := make([]client.Member, len(f.members))
			for i, m := range f.members {
				m.Role = "Watcher"
				ms[i] = m
			}
			teamPreview(c, w, kSolo, ms)
		})
	case kSchedule, kTrigger:
		ui.Column(c).PaddingTop(12).AlignItems(ui.Center).Children(func() {
			if kind == kSchedule {
				text := f.cron()
				if runs := f.nextRuns(1); len(runs) > 0 {
					text = nui.T("Next {0}", nui.RunTime(runs[0], false))
				}
				eventPill(c, "schedule", text)
			} else {
				text := workflows.SourceLabel(f.source)
				if fl := trim(f.filter); fl != "" && f.source != "webhook" {
					text += " · " + fl
				}
				eventPill(c, "trigger", text)
			}
			teamPreview(c, w, team, f.members)
		})
	default:
		teamPreview(c, w, team, f.members)
	}
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// vendorColors are the vendors' colors (ui.tsx vendorColor), for a saved
// template's diagram.
var vendorColors = map[string]string{
	"claude": "#d97757", "claudecode": "#d97757", "anthropic": "#d97757", "openai": "#10a37f", "codex": "#10a37f",
	"gemini": "#4c7cf3", "geminicli": "#4c7cf3", "antigravity": "#4c7cf3", "google": "#4c7cf3", "githubcopilot": "#24292f",
	"copilot": "#24292f", "kimi": "#111111", "moonshot": "#111111", "opencode": "#6e6e73", "qwen": "#615ced", "deepseek": "#4d6bfe",
}

func vendorColor(icon string, def ui.Color) ui.Color {
	if h, ok := vendorColors[strings.ToLower(icon)]; ok {
		return nui.ParseHex(h, def)
	}
	return def
}
