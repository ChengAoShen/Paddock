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
)

// The flow: who asks → what they asked for → the model that answered →
// the account, left to right, each link as thick as its share of the
// window's requests and coloured by the vendor that served it. A request
// an account refused and passed on is a dashed link; a resting account
// is greyed with when it is back. Hover (or tap) a box or a link for its
// numbers and its last decisions; click a conversation to open it, an
// account for its card on Subscriptions. With nothing routed in the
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

// nodeH is every node's height, in every column (one row pitch, nodeH
// plus nodeGap), so neighbouring columns' rows line up. It holds a
// second line: the program, "Automatic" or the quota bar.
const nodeH = 54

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
	tall := float32(0)
	for c := range g.Cols {
		tall = max(tall, float32(len(g.Cols[c]))*(nodeH+nodeGap))
	}
	out := map[string]*placed{}
	for c := range g.Cols {
		y := float32(flowPadY)
		x := float32(c) * (nodeW + gapX)
		for _, n := range g.Cols[c] {
			out[n.ID] = &placed{n: n, x: x, y: y, w: nodeW, h: nodeH}
			y += nodeH + nodeGap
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
	quota  string // the accounts' quota shown: "5h" or "week"
	hover  string // "n:<id>" or "l:<index>"
	tapped string // the phone's opened row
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
			// which quota the accounts show: the 5-hour window is the one
			// that runs out first most days, the week the one that lasts
			if fs.quota == "" {
				fs.quota = "5h"
			}
			// one button that switches between the two, not a second row
			// of segments beside the time range
			label, tip := nui.T("5-hour quota"), nui.T("Showing the 5-hour quota. Click for the weekly one.")
			if fs.quota == "week" {
				label, tip = nui.T("Weekly quota"), nui.T("Showing the weekly quota. Click for the 5-hour one.")
			}
			if nui.Btn(c, label+" ⇄", "", nui.BtnGhost, nui.BtnSm).Tooltip(tip).Clicked() {
				if fs.quota == "week" {
					fs.quota = "5h"
				} else {
					fs.quota = "week"
				}
			}
			win := fs.window
			if nui.Seg(c, &win, nui.Opts("5m", nui.T("5 min"), "1h", nui.T("1 hour"), "today", nui.T("Today"))).Changed() {
				fs.window, fs.hover, fs.tapped = win, "", ""
			}
		})
		if p.Phone {
			phoneFlow(c, p, w, &g, fs)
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
			default:
				a := float32(.38)
				if dim {
					a = .1
				} else if litLink == i || litNode != "" {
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
				e := flowNode(c.Key(fmt.Sprint("n", n.ID)), p, pl, fs.quota, hovered(n.ID) || litNode == "" && litLink < 0 || near[n.ID])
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
				nodeDetails(c, w, g, pl.n, fs.quota).Absolute().Left(x).Top(min(pl.y, max(0, H-170))).ZIndex(5)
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

func flowNode(c *ui.Context, p *nui.Page, pl *placed, quota string, lit bool) ui.Element {
	k := nui.Tok(c)
	n := pl.n
	b := ui.ButtonBase(c).Absolute().Left(pl.x).Top(pl.y).Size(pl.w, pl.h).Padding(10, 10, 6, 10).Radius(10).
		Background(k.SheetBG.Alpha(.92)).Border(1, k.GlassBorder).Justify(ui.Start).AlignItems(ui.Stretch).Label(n.Label)
	b.Shadow(0, 2, 8, 0, k.GlassShadow)
	if b.Hovered() {
		b.BorderColor(k.AccentLine)
	}
	resting := n.Account != nil && client.Resting(n.Account, time.Now())
	if n.Faint && !resting {
		b.BorderStyle(ui.BorderDashed).BorderColor(k.Dash).Background(k.SheetBG.Alpha(.6))
	}
	if resting {
		b.BorderStyle(ui.BorderDashed).Opacity(.6)
	}
	if !lit {
		b.Opacity(.45)
	}
	if b.Clicked() {
		switch {
		case n.Session != "":
			p.Go("/session/" + n.Session)
		case n.Account != nil:
			p.Go("/quotas?account=" + n.Account.ID)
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
				t := ui.Text(c, label).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0).Tooltip(label) // whole, where a narrow window cuts it
				if n.Col == client.ColRoute || n.Col == client.ColModel {
					t.Font(nui.Mono)
				}
				ui.Box(c).Grow(1)
				if n.Requests > 0 {
					ui.Text(c, fmt.Sprint(n.Requests)).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
				}
			})
			switch {
			case n.Account != nil:
				quotaLine(c, n.Account, quota, pl.w < 185)
			case n.Automatic:
				ui.Text(c, nui.T("Automatic")).FontSize(nui.FS2xs).FontWeight(600).TextColor(k.AccentInk).SingleLine()
			case n.Sub != "" && n.Col == client.ColAsk:
				ui.Text(c, n.Sub).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine()
			}
		})
	})
	return b
}

// quotaLine is an account's quota left as a bar and when it renews:
// "used up · resets 14:32" when resting.
func quotaLine(c *ui.Context, a *client.Account, kind string, compact bool) {
	k := nui.Tok(c)
	now := time.Now()
	// a window used up anywhere rests the account, whichever is shown
	if full, ok := client.TightestQuota(a, now); ok && full.UsedPercent >= 100 {
		kind = full.Kind
	}
	window, ok := client.TightestQuotaIn(a, now, kind)
	reset := window.ResetAt
	name := nui.QuotaWindowName(window)
	if window.Kind == "5h" && window.Scope == "" {
		name = nui.T("{0}h", 5)
	}
	if !a.RestUntil.After(now) && ok && window.UsedPercent >= 100 && a.OnCredits() {
		// used up, going on on its credits: not resting
		s := name + " · " + nui.T("On credits")
		if cs := nui.CreditsText(a.Credits); cs != "" {
			s += " · " + cs
		}
		quotaText(c, s, time.Time{}, compact, k.OrangeFG)
		return
	}
	if a.RestUntil.After(now) || (ok && window.UsedPercent >= 100) {
		at := a.RestUntil
		if at.IsZero() || at.Before(now) {
			at = reset
		}
		s := nui.T("Used up")
		if ok && window.UsedPercent >= 100 {
			s = name + " · " + s
		}
		quotaText(c, s, at, compact, k.RedFG)
		return
	}
	if !ok {
		s := nui.T("No quota reading")
		for _, w := range a.Windows {
			if w.Kind == "balance" {
				s = nui.T("Balance {0}", fmt.Sprintf("%.2f %s", w.Balance, w.Currency))
			}
		}
		ui.Text(c, s).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine()
		return
	}
	left := max(0, 100-window.UsedPercent)
	col := k.Green
	switch {
	case left < 10:
		col = k.Red
	case left < 30:
		col = k.Orange
	}
	ui.Column(c).Gap(3).Children(func() {
		nui.FillBar(c, float32(left/100), col, 4)
		s := nui.T("{0} · {1}% left", name, int(math.Round(left)))
		quotaText(c, s, reset, compact, k.Text3)
	})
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

func nodeDetails(c *ui.Context, w *client.Workspace, g *client.FlowGraph, n client.FlowNode, quota string) ui.Element {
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
			quotaLine(c, n.Account, quota, false)
		}
		if n.Session != "" {
			ui.Text(c, nui.T("Click to open the conversation")).FontSize(nui.FS2xs).TextColor(k.Text3)
		} else if n.Account != nil {
			ui.Text(c, nui.T("Click to see it in Subscriptions")).FontSize(nui.FS2xs).TextColor(k.Text3)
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
		if !l.Faint {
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

// phoneFlow is the flow as stacked sections with bars: who asks, what
// they asked for, the accounts. Tap a row for its numbers.
func phoneFlow(c *ui.Context, p *nui.Page, w *client.Workspace, g *client.FlowGraph, fs *flowState) {
	k := nui.Tok(c)
	total := max(g.Requests, 1)
	ui.Column(c).Gap(14).Margin(12, 0, 0, 0).Children(func() {
		for _, col := range []int{client.ColAsk, client.ColRoute, client.ColAccount} {
			nodes := g.Cols[col]
			if len(nodes) == 0 {
				continue
			}
			ui.Column(c.Key(fmt.Sprint("sec", col))).Gap(6).Children(func() {
				ui.Text(c, nui.T(colNames[col])).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text3)
				for _, n := range nodes {
					open := fs.tapped == n.ID
					row := ui.ButtonBase(c.Key(fmt.Sprint("p", n.ID))).Padding(6, 0).Gap(4).Justify(ui.Start).AlignItems(ui.Stretch).Label(n.Label)
					if row.Clicked() {
						if open {
							fs.tapped = ""
						} else {
							fs.tapped = n.ID
						}
					}
					if n.Account != nil && client.Resting(n.Account, time.Now()) {
						row.Opacity(.6)
					}
					row.Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								switch {
								case n.Group != "":
									nui.Icon(c, "arrow.triangle.branch", 14).TextColor(k.Text2)
								case n.Icon != "":
									nui.Logo(c, n.Icon, "", 14)
								}
								label := nodeLabel(n)
								ui.Text(c, label).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
								if n.Automatic {
									ui.Text(c, nui.T("Automatic")).FontSize(nui.FS2xs).FontWeight(600).TextColor(k.AccentInk)
								} else if n.Col == client.ColAsk && n.Sub != "" {
									ui.Text(c, n.Sub).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine().Shrink(2).MinWidth(0)
								}
								ui.Box(c).Grow(1)
								if n.Requests > 0 {
									ui.Text(c, fmt.Sprint(n.Requests)).FontSize(nui.FSXs).TextColor(k.Text3)
								}
							})
							if n.Account != nil {
								quotaLine(c, n.Account, fs.quota, false)
							} else if !g.Configured {
								nui.FillBar(c, float32(n.Requests)/float32(total), vendorCol(k, flowIcon(g, n)), 4)
							}
						})
					})
					if open {
						ui.Column(c.Key(fmt.Sprint("o", n.ID))).Padding(4, 0, 8, 20).Gap(4).Children(func() {
							if !g.Configured {
								numbers(c, n.Requests, n.Tokens, n.CostUSD)
							}
							if n.Refused > 0 {
								ui.Text(c, nui.T("Passed {0} on to another account", n.Refused)).FontSize(nui.FSSm).TextColor(k.RedFG)
							}
							lastDecisions(c, client.Decisions(w, n.ID, 3))
							ui.Row(c).Gap(8).Children(func() {
								if n.Session != "" && nui.Btn(c, nui.T("Open"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
									p.Go("/session/" + n.Session)
								}
								if n.Account != nil && nui.Btn(c, nui.T("Subscriptions"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
									p.Go("/quotas?account=" + n.Account.ID)
								}
							})
						})
					}
				}
			})
		}
	})
}

// flowIcon is the vendor most of a node's requests went to.
func flowIcon(g *client.FlowGraph, n client.FlowNode) string {
	best, icon := 0, n.Icon
	for _, l := range g.Links {
		if (l.From == n.ID || l.To == n.ID) && !l.Refused && l.Requests > best {
			best, icon = l.Requests, l.Icon
		}
	}
	return icon
}
