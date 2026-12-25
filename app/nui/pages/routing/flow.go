package routing

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/quotaview"
)

// The flow: who asks → what they asked for → the model that answered →
// the account, left to right, each link as thick as its share of the
// window's requests and coloured by the vendor that served it. A request
// an account refused and passed on is a dashed link; a direct
// conversation (0.0.22) is a dotted line straight from it to the account it
// runs on, past the gateway, with no numbers; a resting account
// is greyed with when it is back. Hover (or tap) a box or a link for its
// numbers and its last decisions; click a conversation to open it, an
// account for its details in a popover by its box. With nothing routed in the
// window the flow is drawn from the setup alone, faintly.
//
// Taken from Magpie's routing view (internal/gui/assets/plugins/routing):
// the left-to-right columns ending in the account rows, each with its
// quota bar, a resting account drawn apart with when it is back, and a
// plain sentence for each decision. Added: a column for what was asked
// and the models between, link thickness for volume (Magpie's wires are
// all one width), windows of time.

// colNames are the columns' headings, English.
var colNames = [4]string{"Who asks", "Asked for", "Model", "Account"}

// nodeH is a node's height: its name and a second line (the program,
// "Automatic"). An account's box is acctH tall: its name over its 5-hour
// and weekly windows, two thin bars (PLAN-整修 (git history) 3.6: both at once). Every
// column starts right under its heading; the shorter ones end early.
const (
	nodeH = 54
	acctH = 76
)

// colNodeH is the height of col's boxes.
func colNodeH(col int) float32 {
	if col == client.ColAccount {
		return acctH
	}
	return nodeH
}

const (
	nodeGap   = 8
	flowPadY  = 30 // room for the headings
	maxThick  = 30
	minThick  = 2
	faintLine = 1.2
)

// placed is a node with its box in the stage.
type placed struct {
	n          client.FlowNode
	x, y, w, h float32
}

// flowLayout places g's nodes in a stage W wide.
func flowLayout(g *client.FlowGraph, W float32) (map[string]*placed, float32, float32) {
	nodeW := min(230, max(150, (W-3*110)/4))
	gapX := (W - 4*nodeW) / 3
	colH := func(c int) float32 { return float32(len(g.Cols[c])) * (colNodeH(c) + nodeGap) }
	tall := float32(0)
	for c := range g.Cols {
		tall = max(tall, colH(c))
	}
	out := map[string]*placed{}
	for c := range g.Cols {
		y := float32(flowPadY) // under its heading; a shorter column ends early
		x := float32(c) * (nodeW + gapX)
		h := colNodeH(c)
		for _, n := range g.Cols[c] {
			out[n.ID] = &placed{n: n, x: x, y: y, w: nodeW, h: h}
			y += h + nodeGap
		}
	}
	return out, flowPadY + tall + 4, nodeW
}

// ribbon is a link's shape: its band at each end.
type ribbon struct {
	l                  client.FlowLink
	x0, y0, x1, y1, th float32
}

func (r ribbon) path() *ui.Path {
	mid := (r.x0 + r.x1) / 2
	return (&ui.Path{}).MoveTo(r.x0, r.y0).CubeTo(mid, r.y0, mid, r.y1, r.x1, r.y1).
		LineTo(r.x1, r.y1+r.th).CubeTo(mid, r.y1+r.th, mid, r.y0+r.th, r.x0, r.y0+r.th).Close()
}

func (r ribbon) center() *ui.Path {
	mid := (r.x0 + r.x1) / 2
	a, b := r.y0+r.th/2, r.y1+r.th/2
	return (&ui.Path{}).MoveTo(r.x0, a).CubeTo(mid, a, mid, b, r.x1, b)
}

// ribbons lays the links out as bands stacked at each node, the
// busiest share of the window's requests the thickest.
func ribbons(g *client.FlowGraph, at map[string]*placed) []ribbon {
	total := 0
	for _, l := range g.Links {
		total = max(total, l.Requests)
	}
	busiest := max(g.Requests, total, 1)
	thick := func(l client.FlowLink) float32 {
		if l.Faint {
			return faintLine
		}
		t := float32(l.Requests) / float32(busiest) * maxThick
		return max(minThick, t)
	}
	var out []ribbon
	for _, l := range g.Links {
		a, b := at[l.From], at[l.To]
		if a == nil || b == nil {
			continue
		}
		out = append(out, ribbon{l: l, x0: a.x + a.w, x1: b.x, th: thick(l)})
	}
	// stack the bands at each end, in the order of the other end
	stack := func(end func(*ribbon) (*float32, string, float32)) {
		byNode := map[string][]*ribbon{}
		for i := range out {
			_, id, _ := end(&out[i])
			byNode[id] = append(byNode[id], &out[i])
		}
		for id, rs := range byNode {
			p := at[id]
			slices.SortStableFunc(rs, func(a, b *ribbon) int {
				_, _, ka := end(a)
				_, _, kb := end(b)
				return int(ka - kb)
			})
			sum := float32(0)
			for _, r := range rs {
				sum += r.th
			}
			squeeze := float32(1) // squeezed, the bands overlap
			if room := p.h - 6; sum > room {
				squeeze = room / sum
			}
			y := p.y + p.h/2 - sum*squeeze/2
			for _, r := range rs {
				ptr, _, _ := end(r)
				*ptr = y
				y += r.th * squeeze
			}
		}
	}
	stack(func(r *ribbon) (*float32, string, float32) { return &r.y0, r.l.From, at[r.l.To].y })
	stack(func(r *ribbon) (*float32, string, float32) { return &r.y1, r.l.To, at[r.l.From].y })
	return out
}

// vendorCol is a vendor's colour for links, legible on the theme: a near
// black one is the text's in the dark.
func vendorCol(icon string) s.Color {
	k := nui.Tok()
	c := nui.VendorColor(icon, k.Accent)
	if c == s.Hex("#111111") {
		return s.LightDark(c, k.Text2)
	}
	return c
}

// groupPath is the nodes and links a group's requests take: the askers
// that asked for it, its node, and onward to the models and accounts.
// nil when no group is hovered.
func groupPath(rs []ribbon, group string) (map[string]bool, map[int]bool) {
	if group == "" {
		return nil, nil
	}
	rid := "r:group/" + group
	nodes := map[string]bool{rid: true}
	links := map[int]bool{}
	for i, r := range rs {
		if r.l.To == rid {
			nodes[r.l.From], links[i] = true, true
		}
	}
	for changed := true; changed; {
		changed = false
		for i, r := range rs {
			if nodes[r.l.From] && !links[i] && !strings.HasPrefix(r.l.From, "a:") {
				nodes[r.l.To], links[i], changed = true, true, true
			}
		}
	}
	return nodes, links
}

// graph is the flow of a time range, followed.
func (p *page) graph(window func() string) *ui.Memo[client.FlowGraph] {
	return ui.NewMemoFunc(func() client.FlowGraph {
		w := p.Workspace()
		if w == nil {
			return client.FlowGraph{}
		}
		return client.FoldFlow(w, window())
	}, func(a, b client.FlowGraph) bool { return reflect.DeepEqual(a, b) })
}

// flow is the panel of the flow of the window chosen.
func (p *page) flow() {
	k := nui.Tok()
	whole := p.graph(p.window.Get)
	g := ui.NewMemoFunc(func() used { return usedOnly(whole.Get()) }, func(a, b used) bool { return reflect.DeepEqual(a, b) })
	nui.Panel().Style(s.Padding(14, 16, 12, 16), s.Margin(0, 0, 22, 0)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(200), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(nui.T("Where requests go")).Style(s.FontWeight(600), s.TextColor(k.Text))
				ui.Text(func() string { v := g.Get(); return flowSummary(&v.FlowGraph) }).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.SingleLine(true))
			})
			if p.Phone {
				return
			}
			// The time range counts the requests; the accounts show every
			// quota window whatever it is.
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				nui.SectLabel(nui.T("Time range")).Tooltip(nui.T("The requests counted in the flow"))
				nui.Seg(p.window, nui.Opts("5m", nui.T("5 min"), "1h", nui.T("1 hour"), "today", nui.T("Today")), nil)
			})
		})
		if p.Phone {
			p.phoneFlow() // flowphone.go
			return
		}
		outer := ui.Column().Style(s.Margin(12, 0, 0, 0), s.MinWidth(0))
		room := p.Room(outer, 34) // in the panel's padding and rim
		wide := func() bool { return room() >= flowMinW || room() <= 0 }
		outer.Children(func() {
			ui.Show(wide, func() { p.stage(g, ui.Box().Style(s.MinWidth(0)), func() float32 { return max(room(), flowMinW) }) }, func() {
				// Narrower than its four columns need (a narrow window with
				// the sidebar open): the diagram keeps their room and
				// scrolls sideways in its card, its boxes never over one
				// another.
				nui.ScrollX(nil).Style(s.Padding(0, 0, nui.ScrollGutter, 0)).Children(func() {
					p.stage(g, ui.Box().Style(s.Width(flowMinW), s.NoShrink(true)), func() float32 { return flowMinW })
				})
			})
		})
	})
}

// used is the flow with only the accounts it reaches; idle names the rest.
type used struct {
	client.FlowGraph
	idle []string
}

// idleH is the room of the line that counts the accounts not used.
const idleH = 26

func usedOnly(g client.FlowGraph) used {
	u := used{FlowGraph: g}
	u.Cols[client.ColAccount] = nil
	for _, n := range g.Cols[client.ColAccount] {
		if slices.ContainsFunc(g.Links, func(l client.FlowLink) bool { return l.To == n.ID }) {
			u.Cols[client.ColAccount] = append(u.Cols[client.ColAccount], n)
		} else {
			u.idle = append(u.idle, n.Label)
		}
	}
	return u
}

// flowSummary is the window's numbers in a line.
func flowSummary(g *client.FlowGraph) string {
	if g.Configured {
		return nui.T("Nothing routed yet. The lines show where requests would go.")
	}
	line := nui.T("{0} requests", g.Requests)
	if g.Tokens > 0 {
		line += " · " + nui.T("{0} tokens", nui.TokensText(g.Tokens))
	}
	if g.CostUSD > 0 {
		line += " · " + nui.Money(g.CostUSD)
	}
	if g.Refused > 0 {
		line += " · " + nui.T("{0} passed on", g.Refused)
	}
	return line
}

// flowMinW is the least width the desktop's diagram is drawn at: four
// columns of the narrowest boxes, with room for the links between them.
const flowMinW = 4*150 + 3*60

// laid is the diagram laid out.
type laid struct {
	W, H, nodeW float32
	at          map[string]*placed
	links       []ribbon
	idleY       float32 // where the line of the accounts not used goes
}

// lights is what is lit: what the pointer is on, with what it joins, or
// the path of the group hovered in the list.
type lights struct {
	node  string          // the node under the pointer
	link  int             // the link under it, -1 for none
	near  map[string]bool // the nodes they join
	nodes map[string]bool // the group's path; nil when none is hovered
	links map[int]bool
}

// lit: the node is not dimmed.
func (l lights) lit(id string) bool {
	if l.nodes != nil {
		return l.nodes[id]
	}
	return l.node == id || l.node == "" && l.link < 0 || l.near[id]
}

// linkAt is the link at a place of the stage, the last drawn first; a thin
// one is as wide as a finger's.
func (l laid) linkAt(x, y float32) int {
	for i := len(l.links) - 1; i >= 0; i-- {
		r := l.links[i]
		if r.path().Contains(x, y) {
			return i
		}
		if r.th < 8 {
			r.y0 -= (8 - r.th) / 2
			r.y1 -= (8 - r.th) / 2
			r.th = 8
			if r.path().Contains(x, y) {
				return i
			}
		}
	}
	return -1
}

// stage draws the diagram in e, W wide.
func (p *page) stage(g *ui.Memo[used], e ui.Element, W func() float32) {
	k := nui.Tok()
	lay := ui.NewMemoFunc(func() laid {
		v := g.Get()
		at, H, nodeW := flowLayout(&v.FlowGraph, W())
		l := laid{W: W(), H: H, nodeW: nodeW, at: at, links: ribbons(&v.FlowGraph, at)}
		if len(v.idle) > 0 {
			l.idleY = flowPadY + float32(len(v.Cols[client.ColAccount]))*(acctH+nodeGap)
			l.H = max(l.H, l.idleY+idleH)
		}
		return l
	}, nil)
	node, link := ui.NewSignal(""), ui.NewSignal(-1) // under the pointer
	point := ui.NewSignal(ui.Point{})
	light := ui.NewMemoFunc(func() lights {
		l := lights{node: node.Get(), link: link.Get(), near: map[string]bool{}}
		if l.node != "" {
			l.link = -1
		}
		rs := lay.Get().links
		l.nodes, l.links = groupPath(rs, p.lit.Get())
		for i, r := range rs {
			if l.node != "" && (r.l.From == l.node || r.l.To == l.node) || i == l.link {
				l.near[r.l.From], l.near[r.l.To] = true, true
			}
		}
		return l
	}, func(a, b lights) bool { return reflect.DeepEqual(a, b) })
	e.Style(s.Height(func() float32 { return lay.Get().H }))
	e.OnPointerMove(func(x, y float32) {
		i := lay.Peek().linkAt(x, y)
		link.Set(i)
		if i >= 0 && node.Peek() == "" {
			point.Set(ui.Point{X: x, Y: y})
		}
	})
	e.OnHover(func(in bool) {
		if !in {
			link.Set(-1)
		}
	})
	e.Draw(func(pt *ui.Painter, box ui.Rect) { drawLinks(pt, box, lay.Peek().links, light.Peek()) })
	repaintOn(e, func() { lay.Get(); light.Get() })
	ids := ui.NewMemoFunc(func() []string {
		var out []string
		for _, col := range g.Get().Cols {
			for _, n := range col {
				out = append(out, n.ID)
			}
		}
		return out
	}, slices.Equal)
	e.Children(func() {
		for i, name := range colNames {
			ui.Text(nui.T(name)).Style(s.FontSize(nui.FSXs), s.FontWeight(600), s.TextColor(k.Text3), s.Position(s.Absolute), s.Top(0), s.SingleLine(true),
				s.Left(func() float32 { l := lay.Get(); return float32(i) * (l.nodeW + (l.W-4*l.nodeW)/3) }), s.Width(func() float32 { return lay.Get().nodeW }))
		}
		ui.For(ids, func(id string) string { return id }, func(id string) {
			p.node(id, func() placed {
				if pl := lay.Get().at[id]; pl != nil {
					return *pl
				}
				return placed{}
			}, func() lights { return light.Get() }).OnHover(func(in bool) {
				if in {
					node.Set(id)
				} else if node.Peek() == id {
					node.Set("")
				}
			})
		})
		ui.Show(func() bool { return len(g.Get().idle) > 0 }, func() {
			ui.Text(func() string { return nui.T("{0} more not used", len(g.Get().idle)) }).
				Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.Position(s.Absolute),
					s.Top(func() float32 { return lay.Get().idleY + 4 }), s.Left(func() float32 { l := lay.Get(); return l.W - l.nodeW + 10 })).
				Tooltip(func() string { return strings.Join(g.Get().idle, "\n") })
		})
		// The numbers of what is under the pointer: a readout in the
		// diagram, beside the box or the pointer, that takes no input.
		ui.DynamicOn(func() [2]string {
			switch l := light.Get(); {
			case l.node != "":
				return [2]string{"node", l.node}
			case l.link >= 0 && l.link < len(lay.Get().links):
				r := lay.Get().links[l.link].l
				return [2]string{r.From, r.To}
			}
			return [2]string{}
		}, func(what [2]string) {
			w, v, l := p.now(), g.Peek().FlowGraph, lay.Peek()
			switch {
			case what[0] == "":
			case what[0] == "node":
				pl := l.at[what[1]]
				if pl == nil {
					return
				}
				x := pl.x + pl.w + 10
				if x+330 > l.W {
					x = pl.x - 330
				}
				nodeDetails(w, &v, pl.n).Style(s.Left(x), s.Top(min(pl.y, max(0, l.H-170))))
			default:
				i := slices.IndexFunc(l.links, func(r ribbon) bool { return r.l.From == what[0] && r.l.To == what[1] })
				if at := light.Peek().link; at >= 0 && at < len(l.links) {
					i = at // a refused link joins the same two
				}
				if i < 0 {
					return
				}
				linkDetails(w, &v, l.links[i].l).Style(s.Left(func() float32 { return max(0, min(point.Get().X+14, l.W-330)) }),
					s.Top(func() float32 { return min(point.Get().Y+12, max(0, l.H-150)) }))
			}
		})
	})
}

// repaintOn paints e again as what reads reads changes: a Draw follows
// nothing itself.
func repaintOn(e ui.Element, reads func()) {
	ui.Effect(func() {
		reads()
		e.Repaint()
	})
}

// drawLinks paints the links, dimmed where another is lit.
func drawLinks(pt *ui.Painter, box ui.Rect, rs []ribbon, l lights) {
	k := nui.Tok()
	for i, r := range rs {
		r.x0, r.x1 = r.x0+box.X, r.x1+box.X
		r.y0, r.y1 = r.y0+box.Y, r.y1+box.Y
		dim := l.node != "" && r.l.From != l.node && r.l.To != l.node || l.link >= 0 && l.link != i
		if l.nodes != nil {
			dim = !l.links[i]
		}
		alpha := func(plain, dimmed float32) float32 {
			if dim {
				return dimmed
			}
			return plain
		}
		switch {
		case r.l.Faint:
			pt.StrokePath(r.center(), faintLine, k.Dash.Alpha(alpha(.55, .2)))
		case r.l.Refused:
			pt.StrokePath(r.center().Dash(0, 5, 4), max(1.5, r.th*.6), k.Red.Alpha(alpha(.75, .15)))
		case l.link == i || l.node != "" || l.nodes != nil:
			pt.FillPath(r.path(), vendorCol(r.l.Icon).Alpha(alpha(.62, .1)))
		default:
			pt.FillPath(r.path(), vendorCol(r.l.Icon).Alpha(alpha(.38, .1)))
		}
	}
}

// roleNames are a team's role names as the Hub names its members.
var roleNames = map[string]string{"lead": "Lead", "reviewer": "Reviewer", "advisor": "Advisor"}

// nodeLabel is a node's name in the page's language where it is one of
// Paddock's words.
func nodeLabel(n client.FlowNode) string {
	label := n.Label
	if n.Group != "" {
		label = n.Group
	}
	switch {
	case n.ID == "a:":
		label = nui.T("Other conversations")
	case label == "Outside Paddock" || label == "Another conversation" || label == client.NoAccountLabel:
		label = nui.T(label)
	case n.Col == client.ColAsk && roleNames[strings.ToLower(label)] != "":
		// A team's own role names ("Lead", "Reviewer"), which the Hub
		// gives its members, in the page's language.
		label = nui.T(roleNames[strings.ToLower(label)])
	}
	return label
}

// nodeFace is what a box of the flow says.
type nodeFace struct {
	name, label, sub, icon string
	col, requests          int
	group, automatic       bool
	account                bool
	quota                  quotaFace
}

// node is a box of the flow, where at says.
func (p *page) node(id string, at func() placed, light func() lights) ui.Element {
	k := nui.Tok()
	now := func() client.FlowNode { return at().n }
	first := ui.Untrack(now)
	resting := func() bool { a := now().Account; return a != nil && client.Resting(a, time.Now()) }
	bare := func() bool { n := now(); return n.Faint && n.Account == nil }
	path := func() bool { return light().nodes != nil }
	b := kit.Fill(ui.ButtonBase(), k.SheetBG.Alpha(.92), 10).Style(s.Position(s.Absolute),
		s.Left(func() float32 { return at().x }), s.Top(func() float32 { return at().y }), s.Width(func() float32 { return at().w }), s.Height(func() float32 { return at().h }),
		s.Padding(10, 10, 6, 10), s.BorderWidth(1), s.BorderColor(k.GlassBorder), s.Justify(s.Start), s.Align(s.Stretch), s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: k.GlassShadow}),
		s.Hover(s.BorderColor(k.AccentLine)),
		s.When(bare, s.BorderStyle(s.Dashed), s.BorderColor(k.Dash), s.Background(k.SheetBG.Alpha(.6))),
		s.When(resting, s.BorderStyle(s.Dashed)),
		s.When(func() bool { return !light().lit(id) && (first.Account == nil || path()) }, s.Opacity(.45)),
		s.When(func() bool { return path() && light().lit(id) }, s.BorderColor(k.AccentLine))).
		Label(func() string { return now().Label })
	switch {
	case first.Session != "":
		b.OnClick(func() { p.Go("/session/" + first.Session) })
	case first.Account != nil:
		// An account's details float by its box (SPEC §7): the quotas
		// card's popover, nothing unfolding under the diagram.
		open := ui.NewSignal(false)
		b.OnClick(func() { open.Set(!open.Peek()) })
		kit.Popover(b, open, kit.PopoverOpts{Width: 380}, func(func()) { quotaview.Detail(p.Page, first.Account.ID) })
	}
	b.Children(func() {
		ui.DynamicOn(func() nodeFace {
			n := now()
			f := nodeFace{name: n.Label, label: nodeLabel(n), sub: n.Sub, icon: n.Icon, col: n.Col, requests: n.Requests, group: n.Group != "", automatic: n.Automatic, account: n.Account != nil}
			if n.Account != nil {
				f.quota = quotaOf(n.Account, at().w < 185)
			}
			return f
		}, func(f nodeFace) { f.draw() })
	})
	return b
}

func (f nodeFace) draw() {
	k := nui.Tok()
	tiny := s.Of(s.FontSize(nui.FS2xs), s.SingleLine(true))
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Justify(s.Start)).Children(func() {
		ui.Row().Style(s.Gap(6), s.MinWidth(0), s.Align(s.Center)).Children(func() {
			switch {
			case f.group:
				nui.Icon("arrow.triangle.branch", 14).Style(s.TextColor(k.Text2))
			case f.icon != "":
				nui.Logo(f.icon, "", 14)
			}
			model := f.col == client.ColRoute || f.col == client.ColModel
			look := s.Of(s.FontSize(nui.FSSm), s.FontWeight(550), s.TextColor(k.Text), s.Shrink(1), s.MinWidth(0))
			shown := f.label
			if model {
				look = s.Of(look, s.Font(nui.Mono))
			}
			if model && !f.automatic {
				// A model's long name wraps after its dashes and slashes
				// (two lines at most); its hover tip says it whole.
				shown, look = breakName(f.label), s.Of(look, s.MaxLines(2))
			} else {
				look = s.Of(look, s.SingleLine(true))
			}
			ui.Text(shown).Style(look).Tooltip(f.label)
			ui.Spacer()
			if f.requests > 0 {
				ui.Text(strconv.Itoa(f.requests)).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.NoShrink(true))
			}
		})
		switch {
		case f.account:
			f.quota.draw()
		case f.automatic:
			ui.Text(nui.T("Automatic")).Style(tiny, s.FontWeight(600), s.TextColor(k.AccentInk))
		case f.sub != "" && f.col == client.ColAsk:
			ui.Text(f.sub).Style(tiny, s.TextColor(k.Text3))
		}
	})
}

// quotaFace is an account box's quota: its 5-hour and weekly windows (the
// first two the account has), a thin bar each with its name and what is
// left; the rest are in the box's details. Used up and resting, or going
// on on its credits, it says so in a line; an API key says its balance, or
// that it has no reading.
type quotaFace struct {
	line, tip string
	credits   bool // the line is that it goes on on its credits
	none      string
	bars      [2]quotaBar
}

type quotaBar struct {
	name, tip string
	left      int
}

func quotaOf(a *client.Account, compact bool) quotaFace {
	now := time.Now()
	full, ok := client.TightestQuota(a, now)
	usedUp := ok && full.UsedPercent >= 100
	resting := a.RestUntil.After(now)
	name := nui.QuotaWindowName
	if !resting && usedUp && a.OnCredits() {
		line := name(full) + " · " + nui.T("On credits")
		if cs := nui.CreditsText(a.Credits); cs != "" {
			line += " · " + cs
		}
		return quotaFace{line: line, tip: line, credits: true}
	}
	var f quotaFace
	ws := boxWindows(a, now)
	if resting || usedUp {
		at := a.RestUntil
		if at.IsZero() || at.Before(now) {
			at = full.ResetAt
		}
		f.line = nui.T("Used up")
		if usedUp {
			f.line = name(full) + " · " + f.line
			// The line says the used-up window: its bar is not drawn again.
			ws = slices.DeleteFunc(ws, func(q client.QuotaWindow) bool { return q.Kind == full.Kind && q.Scope == full.Scope })
		}
		ws = ws[:min(1, len(ws))] // the line took one row's room
		f.tip = f.line
		if tip := nui.ResetTip(at); tip != "" {
			f.tip += " · " + tip
		}
		if text := nui.ResetText(at); text != "" && !compact {
			f.line += " · " + text
		}
	} else if len(ws) == 0 {
		f.none = nui.T("No quota reading")
		for _, w := range a.Windows {
			if w.Kind == "balance" {
				f.none = nui.T("Balance {0}", fmt.Sprintf("%.2f %s", w.Balance, w.Currency))
			}
		}
	}
	for i, q := range ws {
		b := quotaBar{name: name(q), left: int(math.Round(max(0, 100-q.UsedPercent)))}
		b.tip = b.name + " · " + nui.T("{0}% left", b.left)
		if r := nui.ResetTip(q.ResetAt); r != "" {
			b.tip += " · " + r
		}
		f.bars[i] = b
	}
	return f
}

func (f quotaFace) draw() {
	k := nui.Tok()
	tiny := s.Of(s.FontSize(nui.FS2xs), s.SingleLine(true))
	if f.line != "" {
		col := k.RedFG
		if f.credits {
			col = k.OrangeFG
		}
		ui.Text(f.line).Style(tiny, s.TextColor(col), s.MinWidth(0)).Tooltip(f.tip)
	}
	if f.none != "" {
		ui.Text(f.none).Style(tiny, s.TextColor(k.Text3))
	}
	if f.bars[0].name == "" {
		return
	}
	nameW := float32(34)
	if nui.Lang() != "zh" {
		nameW = 54 // "This month"
	}
	ui.Column().Style(s.Gap(4), s.MinWidth(0)).Children(func() {
		for _, b := range f.bars {
			if b.name == "" {
				continue
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Tooltip(b.tip).Children(func() {
				ui.Text(b.name).Style(tiny, s.TextColor(k.Text3), s.Width(nameW), s.NoShrink(true))
				kit.QuotaBar(b.left).Style(s.MinWidth(16))
				ui.Text(fmt.Sprintf("%d%%", b.left)).Style(tiny, s.TextColor(k.Text2), s.Width(30), s.TextAlign(s.End), s.NoShrink(true))
			})
		}
	})
}

// boxWindows are the windows an account's box shows: its 5-hour and
// weekly ones first, the rest after, two at most; no balance.
func boxWindows(a *client.Account, now time.Time) []client.QuotaWindow {
	var out []client.QuotaWindow
	for _, pass := range []func(client.QuotaWindow) bool{
		func(q client.QuotaWindow) bool { return q.Kind == "5h" && q.Scope == "" },
		func(q client.QuotaWindow) bool { return q.Kind == "week" && q.Scope == "" },
		func(q client.QuotaWindow) bool { return true },
	} {
		for _, q := range a.Windows {
			q = q.Current(now)
			if q.Kind == "balance" || !pass(q) || slices.ContainsFunc(out, func(o client.QuotaWindow) bool { return o.Kind == q.Kind && o.Scope == q.Scope }) {
				continue
			}
			out = append(out, q)
		}
	}
	return out[:min(2, len(out))]
}

// breakName lets a model's name wrap after its dashes and slashes (a zero
// width space), not mid-word.
func breakName(s string) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteRune(r)
		if r == '-' || r == '/' || r == '_' || r == ':' {
			b.WriteRune('\u200b')
		}
	}
	return b.String()
}
