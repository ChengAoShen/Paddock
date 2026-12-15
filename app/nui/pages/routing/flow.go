package routing

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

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
// and weekly windows, two thin bars (docs/archive/PLAN-整修 3.6: both at once). Every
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
	// directLine is a direct conversation's line (no counts to size it).
	directLine = 2.5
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
		if l.Direct {
			return directLine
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
			s := float32(1) // squeezed, the bands overlap
			if room := p.h - 6; sum > room {
				s = room / sum
			}
			y := p.y + p.h/2 - sum*s/2
			for _, r := range rs {
				ptr, _, _ := end(r)
				*ptr = y
				y += r.th * s
			}
		}
	}
	stack(func(r *ribbon) (*float32, string, float32) { return &r.y0, r.l.From, at[r.l.To].y })
	stack(func(r *ribbon) (*float32, string, float32) { return &r.y1, r.l.To, at[r.l.From].y })
	return out
}

// vendorCol is a vendor's colour for links, legible on the theme.
func vendorCol(k *nui.Tokens, icon string) ui.Color {
	c := nui.VendorColor(icon, k.Accent)
	if k.Dark && int(c.R)+int(c.G)+int(c.B) < 115 {
		return k.Text2
	}
	return c
}

// flowState is the flow's state on the page.
type flowState struct {
	window string
	hover  string // "n:<id>" or "l:<index>"
	tapped string // the phone's opened row
	// group is the group hovered in the list (SPEC §7): its path is lit.
	group string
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

// flowView draws the flow of the window chosen.
func flowView(c *ui.Context, p *nui.Page, w *client.Workspace, fs *flowState) {
	k := nui.Tok(c)
	if fs.window == "" {
		fs.window = "1h"
	}
	g := client.FoldFlow(w, fs.window)
	nui.Panel(c).Padding(14, 16, 12, 16).Margin(0, 0, 22, 0).Children(func() {
		ui.Row(c).Wrap().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Basis(200).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, nui.T("Where requests go")).FontWeight(600).TextColor(k.Text)
				ui.Text(c, flowSummary(&g)).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine()
			})
			if p.Phone {
				return
			}
			// The time range counts the requests; the accounts show every
			// quota window whatever it is.
			win := fs.window
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				nui.SectLabel(c, nui.T("Time range")).Tooltip(nui.T("The requests counted in the flow"))
				if nui.Seg(c, &win, nui.Opts("5m", nui.T("5 min"), "1h", nui.T("1 hour"), "today", nui.T("Today"))).Changed() {
					fs.window, fs.hover, fs.tapped = win, "", ""
				}
			})
		})
		if p.Phone {
			phoneFlow(c, p, w, fs)
			return
		}
		desktopFlow(c, p, w, &g, fs)
	})
}

// flowSummary is the window's numbers in a line.
func flowSummary(g *client.FlowGraph) string {
	if g.Configured {
		return nui.T("Nothing routed yet. The lines show where requests would go.")
	}
	s := nui.T("{0} requests", g.Requests)
	if g.Tokens > 0 {
		s += " · " + nui.T("{0} tokens", nui.TokensText(g.Tokens))
	}
	if g.CostUSD > 0 {
		s += " · " + nui.Money(g.CostUSD)
	}
	if g.Refused > 0 {
		s += " · " + nui.T("{0} passed on", g.Refused)
	}
	return s
}

func desktopFlow(c *ui.Context, p *nui.Page, w *client.Workspace, g *client.FlowGraph, fs *flowState) {
	outer := ui.Column(c).Margin(12, 0, 0, 0).MinWidth(0)
	W := nui.Room(outer, "flow", 34) // in the panel's padding and rim
	if W <= 0 {
		W = 1100
	}
	outer.Children(func() {
		if W >= flowMinW {
			flowStage(c, p, w, g, fs, ui.Box(c).MinWidth(0), W)
			return
		}
		// Narrower than its four columns need (a narrow window with the
		// sidebar open): the diagram keeps their room and scrolls
		// sideways in its card, its boxes never over one another.
		nui.ScrollX(c, nil).PaddingBottom(nui.ScrollGutter).Children(func() {
			flowStage(c, p, w, g, fs, ui.Box(c).Width(flowMinW).Shrink(0), flowMinW)
		})
	})
}

// flowMinW is the least width the desktop's diagram is drawn at: four
// columns of the narrowest boxes, with room for the links between them.
const flowMinW = 4*150 + 3*60

// flowStage draws the diagram in stage, W wide.
func flowStage(c *ui.Context, p *nui.Page, w *client.Workspace, g *client.FlowGraph, fs *flowState, stage ui.Element, W float32) {
	k := nui.Tok(c)
	at, H, nodeW := flowLayout(g, W)
	rs := ribbons(g, at)
	stage.Height(H)
	// the hovered link, by the pointer
	px, py, over := stage.PointerPosition()
	if over && !strings.HasPrefix(fs.hover, "n:") {
		fs.hover = ""
		for i := len(rs) - 1; i >= 0; i-- {
			r := rs[i]
			hit := r.path().Contains(px, py)
			if !hit && r.th < 8 { // thin links: a band around the line
				fat := r
				fat.th = 8
				fat.y0 -= (8 - r.th) / 2
				fat.y1 -= (8 - r.th) / 2
				hit = fat.path().Contains(px, py)
			}
			if hit {
				fs.hover = fmt.Sprint("l:", i)
				break
			}
		}
	} else if !over {
		fs.hover = ""
	}
	hovered := func(id string) bool { return fs.hover == "n:"+id }
	litNode := ""
	if strings.HasPrefix(fs.hover, "n:") {
		litNode = strings.TrimPrefix(fs.hover, "n:")
	}
	litLink := -1
	if strings.HasPrefix(fs.hover, "l:") {
		fmt.Sscan(strings.TrimPrefix(fs.hover, "l:"), &litLink)
	}
	gNodes, gLinks := groupPath(rs, fs.group)
	// the nodes the hovered node or link joins stay lit
	near := map[string]bool{}
	for i, r := range rs {
		if r.l.From == litNode || r.l.To == litNode || i == litLink {
			near[r.l.From], near[r.l.To] = true, true
		}
	}
	stage.Draw(func(pt *ui.Painter, box ui.Rect) {
		for i, r := range rs {
			r.x0, r.x1 = r.x0+box.X, r.x1+box.X
			r.y0, r.y1 = r.y0+box.Y, r.y1+box.Y
			col := vendorCol(k, r.l.Icon)
			dim := (litNode != "" && r.l.From != litNode && r.l.To != litNode) || (litLink >= 0 && litLink != i)
			if gNodes != nil {
				dim = !gLinks[i]
			}
			switch {
			case r.l.Faint:
				a := float32(.55)
				if dim {
					a = .2
				}
				pt.StrokePath(r.center(), faintLine, k.Dash.Alpha(a))
			case r.l.Refused:
				a := float32(.75)
				if dim {
					a = .15
				}
				pt.StrokePath(r.center().Dash(0, 5, 4), max(1.5, r.th*.6), k.Red.Alpha(a))
			case r.l.Direct:
				a := float32(.8)
				if dim {
					a = .2
				}
				pt.StrokePath(r.center().Dash(0, 2, 3), directLine, col.Alpha(a))
			default:
				a := float32(.38)
				if dim {
					a = .1
				} else if litLink == i || litNode != "" || gNodes != nil {
					a = .62
				}
				pt.FillPath(r.path(), col.Alpha(a))
			}
		}
	})
	stage.Children(func() {
		for c2 := range colNames {
			x := float32(c2) * (nodeW + (W-4*nodeW)/3)
			ui.Text(c.Key(fmt.Sprint("h", c2)), nui.T(colNames[c2])).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text3).
				Absolute().Left(x).Top(0).Width(nodeW).SingleLine()
		}
		for _, col := range g.Cols {
			for _, n := range col {
				pl := at[n.ID]
				lit := hovered(n.ID) || litNode == "" && litLink < 0 || near[n.ID]
				if gNodes != nil {
					lit = gNodes[n.ID]
				}
				e := flowNode(c.Key(fmt.Sprint("n", n.ID)), p, pl, fs, lit)
				if e.Hovered() {
					fs.hover = "n:" + n.ID
				} else if fs.hover == "n:"+n.ID {
					fs.hover = ""
				}
			}
		}
		// the details of what is hovered
		switch {
		case litNode != "":
			if pl := at[litNode]; pl != nil {
				x := pl.x + pl.w + 10
				if x+330 > W {
					x = pl.x - 330
				}
				nodeDetails(c, w, g, pl.n).Absolute().Left(x).Top(min(pl.y, max(0, H-170))).ZIndex(5)
			}
		case litLink >= 0 && litLink < len(rs):
			x := min(px+14, W-330)
			linkDetails(c, w, g, rs[litLink].l).Absolute().Left(max(0, x)).Top(min(py+12, max(0, H-150))).ZIndex(5)
		}
	})
}

// flowNode is a box of the flow; lit: not dimmed by another's hover.
// roleNames are a team's role names as the Hub names its members.
var roleNames = map[string]string{"lead": "Lead", "reviewer": "Reviewer", "advisor": "Advisor"}

// nodeLabel is a node's name in the page's language where it is one of
// Paddock's words.
func nodeLabel(n client.FlowNode) string {
	label := n.Label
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

func flowNode(c *ui.Context, p *nui.Page, pl *placed, fs *flowState, lit bool) ui.Element {
	k := nui.Tok(c)
	n := pl.n
	b := kit.Fill(ui.ButtonBase(c).Absolute().Left(pl.x).Top(pl.y).Size(pl.w, pl.h).Padding(10, 10, 6, 10), k.SheetBG.Alpha(.92), 10).Border(1, k.GlassBorder).Justify(ui.Start).AlignItems(ui.Stretch).Label(n.Label)
	b.Shadow(0, 2, 8, 0, k.GlassShadow)
	if b.Hovered() {
		b.BorderColor(k.AccentLine)
	}
	resting := n.Account != nil && client.Resting(n.Account, time.Now())
	if n.Faint && n.Account == nil && !resting {
		b.BorderStyle(ui.BorderDashed).BorderColor(k.Dash).Background(k.SheetBG.Alpha(.6))
	}
	if resting {
		b.BorderStyle(ui.BorderDashed)
	}
	if !lit && (n.Account == nil || fs.group != "") {
		b.Opacity(.45)
	}
	if lit && fs.group != "" {
		b.BorderColor(k.AccentLine)
	}
	if b.Clicked() {
		switch {
		case n.Session != "":
			p.Go("/session/" + n.Session)
		case n.Account != nil:
			if fs.tapped == n.Account.ID {
				fs.tapped = ""
			} else {
				fs.tapped = n.Account.ID
			}
		}
	}
	// An account's details float by its box (SPEC §7): the quotas card's
	// popover, nothing unfolding under the diagram.
	if n.Account != nil && fs.tapped == n.Account.ID {
		open := true
		a := *n.Account
		kit.Popover(c, b, &open, kit.PopoverOpts{Width: 380}, func() {
			quotaview.Detail(c, p, p.Workspace(), a)
		})
		if !open {
			fs.tapped = ""
		}
	}
	b.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Justify(ui.Start).Children(func() {
			ui.Row(c).Gap(6).MinWidth(0).AlignItems(ui.Center).Children(func() {
				switch {
				case n.Group != "":
					nui.Icon(c, "arrow.triangle.branch", 14).TextColor(k.Text2)
				case n.Icon != "":
					nui.Logo(c, n.Icon, "", 14)
				}
				label := nodeLabel(n)
				wraps := (n.Col == client.ColRoute || n.Col == client.ColModel) && !n.Automatic && n.Account == nil
				shown := label
				if wraps {
					shown = breakName(label)
				}
				t := ui.Text(c, shown).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).Shrink(1).MinWidth(0).Tooltip(label) // whole, where a narrow window cuts it
				if wraps {
					// A model's long name wraps after its dashes and slashes
					// (two lines at most); its hover tip says it whole.
					t.Font(nui.Mono).Wrap().MaxLines(2)
				} else {
					t.SingleLine()
					if n.Col == client.ColRoute || n.Col == client.ColModel {
						t.Font(nui.Mono)
					}
				}
				ui.Box(c).Grow(1)
				if n.Requests > 0 {
					ui.Text(c, fmt.Sprint(n.Requests)).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
				}
			})
			switch {
			case n.Account != nil:
				accountQuota(c, n.Account, pl.w < 185)
			case n.Automatic:
				ui.Text(c, nui.T("Automatic")).FontSize(nui.FS2xs).FontWeight(600).TextColor(k.AccentInk).SingleLine()
			case n.Sub != "" && n.Col == client.ColAsk:
				ui.Text(c, n.Sub).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine()
			}
		})
	})
	return b
}

// accountQuota is an account box's quota: its 5-hour and weekly windows
// (the first two the account has), a thin bar each with its name and what
// is left; the rest are in the box's details. Used up and resting, or
// going on on its credits, it says so in a line; an API key says its
// balance, or that it has no reading.
func accountQuota(c *ui.Context, a *client.Account, compact bool) {
	k := nui.Tok(c)
	now := time.Now()
	full, ok := client.TightestQuota(a, now)
	usedUp := ok && full.UsedPercent >= 100
	name := func(q client.QuotaWindow) string {
		if q.Kind == "5h" && q.Scope == "" {
			return nui.T("{0}h", 5)
		}
		return nui.QuotaWindowName(q)
	}
	if !a.RestUntil.After(now) && usedUp && a.OnCredits() {
		s := name(full) + " · " + nui.T("On credits")
		if cs := nui.CreditsText(a.Credits); cs != "" {
			s += " · " + cs
		}
		quotaText(c, s, time.Time{}, compact, k.OrangeFG)
		return
	}
	if a.RestUntil.After(now) || usedUp {
		at := a.RestUntil
		if at.IsZero() || at.Before(now) {
			at = full.ResetAt
		}
		s := nui.T("Used up")
		if usedUp {
			s = name(full) + " · " + s
		}
		quotaText(c, s, at, compact, k.RedFG)
	}
	ws := boxWindows(a, now)
	if len(ws) == 0 {
		if a.RestUntil.After(now) || usedUp {
			return
		}
		s := nui.T("No quota reading")
		for _, w := range a.Windows {
			if w.Kind == "balance" {
				s = nui.T("Balance {0}", fmt.Sprintf("%.2f %s", w.Balance, w.Currency))
			}
		}
		ui.Text(c, s).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine()
		return
	}
	if a.RestUntil.After(now) || usedUp {
		// The red line above says the used-up window: its bar is not
		// drawn again. That line took one row's room.
		if usedUp {
			ws = slices.DeleteFunc(ws, func(q client.QuotaWindow) bool { return q.Kind == full.Kind && q.Scope == full.Scope })
		}
		ws = ws[:min(1, len(ws))]
		if len(ws) == 0 {
			return
		}
	}
	ui.Column(c).Gap(4).MinWidth(0).Children(func() {
		for i, q := range ws {
			left := max(0, 100-q.UsedPercent)
			col := k.Green
			switch {
			case left < 10:
				col = k.Red
			case left < 30:
				col = k.Orange
			}
			tip := name(q) + " · " + nui.T("{0}% left", int(math.Round(left)))
			if r := nui.ResetTip(q.ResetAt); r != "" {
				tip += " · " + r
			}
			ui.Row(c.Key(i)).Gap(6).AlignItems(ui.Center).MinWidth(0).Tooltip(tip).Children(func() {
				ui.Text(c, name(q)).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine().Width(30).Shrink(0)
				nui.FillBar(c, float32(left/100), col, 4).Grow(1).MinWidth(16)
				ui.Text(c, fmt.Sprintf("%d%%", int(math.Round(left)))).FontSize(nui.FS2xs).TextColor(k.Text2).SingleLine().Width(30).TextAlign(ui.End).Shrink(0)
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

func quotaText(c *ui.Context, summary string, reset time.Time, compact bool, color ui.Color) {
	summary0, full := summary, summary
	if text := nui.ResetText(reset); text != "" {
		full += " · " + text
	}
	if !compact {
		summary = full
	}
	if tip := nui.ResetTip(reset); tip != "" {
		full = summary0 + " · " + tip
	}
	ui.Text(c, summary).FontSize(nui.FS2xs).TextColor(color).SingleLine().MinWidth(0).Tooltip(full)
}

// details is the hover card's frame.
func details(c *ui.Context, title string, body func()) ui.Element {
	k := nui.Tok(c)
	return nui.Glass(c, ui.Column(c).Width(320).Padding(10, 12).Gap(6).Radius(12)).Background(k.SheetBG.Alpha(.97)).
		IgnoreInput(true).Children(func() {
		ui.Text(c, title).FontWeight(600).TextColor(k.Text).SingleLine()
		body()
	})
}

func numbers(c *ui.Context, req int, tokens int64, usd float64) {
	k := nui.Tok(c)
	s := nui.T("{0} requests", req)
	if tokens > 0 {
		s += " · " + nui.T("{0} tokens", nui.TokensText(tokens))
	}
	if usd > 0 {
		s += " · " + nui.Money(usd)
	}
	ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.Text2)
}

// lastDecisions lists the last decisions with their reasons.
func lastDecisions(c *ui.Context, rs []client.RouteEntry) {
	k := nui.Tok(c)
	if len(rs) == 0 {
		return
	}
	ui.Text(c, nui.T("Last decisions")).FontSize(nui.FS2xs).FontWeight(600).TextColor(k.Text3).Margin(4, 0, 0, 0)
	for i, r := range rs {
		why := whyOf(r)
		if r.DecisionCode == nil && r.Decision == "" {
			why = r.Model + " · " + r.Account + " · " + why
		}
		ui.Row(c.Key(fmt.Sprint("d", i))).Gap(6).AlignItems(ui.Start).Children(func() {
			ui.Text(c, nui.Clock(r.Time)).FontSize(nui.FS2xs).TextColor(k.Text3).Shrink(0)
			ui.Text(c, why).FontSize(nui.FS2xs).TextColor(k.Text2).MaxLines(2).MinWidth(0)
		})
	}
}

func nodeDetails(c *ui.Context, w *client.Workspace, g *client.FlowGraph, n client.FlowNode) ui.Element {
	k := nui.Tok(c)
	title := n.Label
	if n.ID == "a:" {
		title = nui.T("Other conversations")
	}
	return details(c, title, func() {
		if n.Sub != "" {
			ui.Text(c, n.Sub).FontSize(nui.FSXs).TextColor(k.Text3)
		}
		if g.Configured {
			ui.Text(c, nui.T("Nothing routed here yet")).FontSize(nui.FSSm).TextColor(k.Text3)
		} else {
			numbers(c, n.Requests, n.Tokens, n.CostUSD)
		}
		if n.Refused > 0 {
			ui.Text(c, nui.T("Passed {0} on to another account", n.Refused)).FontSize(nui.FSSm).TextColor(k.RedFG)
		}
		if n.Account != nil {
			// every window, its bars and when each resets
			nui.QuotaBars(c, *n.Account, false)
		}
		if n.Session != "" {
			ui.Text(c, nui.T("Click to open the conversation")).FontSize(nui.FS2xs).TextColor(k.Text3)
		} else if n.Account != nil {
			ui.Text(c, nui.T("Click to show its details")).FontSize(nui.FS2xs).TextColor(k.Text3)
		}
		lastDecisions(c, client.Decisions(w, n.ID, 3))
	})
}

func linkDetails(c *ui.Context, w *client.Workspace, g *client.FlowGraph, l client.FlowLink) ui.Element {
	k := nui.Tok(c)
	name := func(id string) string {
		if n := g.Node(id); n != nil {
			if n.ID == "a:" {
				return nui.T("Other conversations")
			}
			return n.Label
		}
		return id
	}
	return details(c, name(l.From)+" → "+name(l.To), func() {
		switch {
		case l.Faint:
			ui.Text(c, nui.T("Nothing routed here yet")).FontSize(nui.FSSm).TextColor(k.Text3)
		case l.Refused:
			ui.Text(c, nui.T("{0} requests passed on: {1}", l.Requests, translateReasons(l.Reasons))).FontSize(nui.FSSm).TextColor(k.RedFG)
		case l.Direct:
			ui.Text(c, nui.T("Direct: the conversation talks to the vendor itself on this account, not through the gateway. Its usage shows on the account.")).
				FontSize(nui.FSSm).TextColor(k.Text2)
		default:
			numbers(c, l.Requests, l.Tokens, l.CostUSD)
		}
		if len(l.Tiers) > 0 {
			var parts []string
			for _, t := range tiers {
				if n := l.Tiers[t[0]]; n > 0 {
					parts = append(parts, nui.T(t[1])+" "+fmt.Sprint(n))
				}
			}
			ui.Text(c, strings.Join(parts, " · ")).FontSize(nui.FSXs).TextColor(k.Text2)
		}
		if !l.Faint && !l.Direct {
			lastDecisions(c, client.LinkDecisions(w, l, 3))
		}
	})
}

// refusalNames are the gateway's refusal reasons, English.
var refusalNames = map[string]string{"used up": "used up", "rate limited": "rate limited", "lacks the model": "lacks the model", "sign-in refused": "sign-in refused"}

func translateReasons(rs []string) string {
	var out []string
	for _, r := range rs {
		if n, ok := refusalNames[r]; ok {
			r = nui.T(n)
		}
		out = append(out, r)
	}
	return strings.Join(out, ", ")
}

// phoneFlow is the flow on a phone (SPEC §7, the prototype's routeList):
// the accounts, busiest first, each with what is left of its tightest
// window and, under it, who sent it requests and to which model.
func phoneFlow(c *ui.Context, p *nui.Page, w *client.Workspace, fs *flowState) {
	k := nui.Tok(c)
	var edges []client.FlowEdge
	if w.Flow != nil {
		edges = w.Flow.Windows[fs.window]
	}
	type line struct {
		who, model string
		n          int
	}
	type acct struct {
		id, label, icon string
		a               *client.Account
		n               int
		lines           []line
	}
	by := map[string]*acct{}
	var order []*acct
	for _, e := range edges {
		if e.Refused || e.Requests == 0 {
			continue
		}
		id := e.Provider + "/" + e.AccountID
		ac := by[id]
		if ac == nil {
			ac = &acct{id: id, label: e.Account, icon: client.IconFor(e.Provider, e.Upstream)}
			for i := range w.Accounts {
				if w.Accounts[i].ID == id {
					ac.a, ac.label, ac.icon = &w.Accounts[i], w.Accounts[i].Label, w.Accounts[i].Icon
				}
			}
			if ac.label == "" {
				ac.label = e.Provider
			}
			by[id] = ac
			order = append(order, ac)
		}
		ac.n += e.Requests
		model := e.Upstream
		if model == "" {
			model = e.Model
		}
		who := askedBy(w, e.Session)
		if i := slices.IndexFunc(ac.lines, func(l line) bool { return l.who == who && l.model == model }); i >= 0 {
			ac.lines[i].n += e.Requests
		} else {
			ac.lines = append(ac.lines, line{who, model, e.Requests})
		}
	}
	if len(order) == 0 {
		nui.Faint(c, nui.T("Nothing routed yet. The lines show where requests would go."))
		return
	}
	slices.SortStableFunc(order, func(a, b *acct) int { return b.n - a.n })
	most := 1
	for _, ac := range order {
		for _, l := range ac.lines {
			most = max(most, l.n)
		}
	}
	ui.Column(c).Gap(4).Margin(10, 0, 0, 0).Children(func() {
		for i, ac := range order {
			ui.Column(c.Key(ac.id)).Gap(4).Margin(float32(min(i, 1))*8, 0, 0, 0).Children(func() {
				kit.Row(c).Children(func() {
					kit.Avatar(c, ac.icon, ac.label, 18)
					ui.Text(c, ac.label).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					ui.Text(c, nui.T("{0} requests", ac.n)).FontSize(nui.FSXs).TextColor(k.Text2).Shrink(0)
					if ac.a != nil {
						if q, ok := client.TightestQuota(ac.a, time.Now()); ok {
							left := max(0, 100-int(q.UsedPercent+0.5))
							col := k.Text3
							if kit.QuotaLevel(left) == nui.ToneError {
								col = nui.ToneFG(c, nui.ToneError)
							}
							ui.Text(c, nui.T("{0}% left", left)).FontSize(nui.FSXs).TextColor(col).Shrink(0)
						}
					}
				})
				slices.SortStableFunc(ac.lines, func(a, b line) int { return b.n - a.n })
				for j, l := range ac.lines {
					kit.Row(c.Key(j)).Gap(8).Padding(0, 0, 0, 26).Children(func() {
						ui.Text(c, l.who).FontSize(nui.FSXs).TextColor(k.Text).SingleLine().Width(90).Shrink(0)
						ui.Text(c, l.model).Font(nui.Mono).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine().Grow(1).Shrink(1).MinWidth(0)
						nui.FillBar(c, float32(l.n)/float32(most), k.Accent.Alpha(.6), 4).Width(48).Shrink(0)
						ui.Text(c, fmt.Sprint(l.n)).FontSize(nui.FSXs).TextColor(k.Text2).Width(28).Shrink(0).TextAlign(ui.End)
					})
				}
			})
		}
	})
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
