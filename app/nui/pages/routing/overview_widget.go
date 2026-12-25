package routing

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// "Where requests go" on the Overview (SPEC §2.1): at 1×1 today's
// requests; under four columns a list grouped by account (who · model ·
// requests · a share bar); four columns and two rows and up the page's
// flow in small, who asks → model → account, each link as thick as its
// requests. Its nodes come from the page's own fold (client.FoldFlow).

func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "routes", Name: func() string { return nui.T("Where requests go") },
		Icon: "alt_route", Color: s.Hex("#2f9e7f"), Page: "/routing",
		Sizes: [][2]int{{1, 1}, {2, 2}, {4, 2}, {4, 4}},
		Extra: func(p *nui.Page, _ *client.Workspace, _, _ int) {
			g := widgetGraph(p)
			ui.Show(func() bool { return g.Get().Requests > 0 }, func() {
				kit.Faint(func() string { return nui.T("Today") + " · " + nui.T("{0} requests", g.Get().Requests) })
			})
		},
		Draw: routesWidget,
	})
}

// widgetWindow is the time range the widget counts.
const widgetWindow = "today"

func widgetGraph(p *nui.Page) *ui.Memo[client.FlowGraph] {
	return (&page{Page: p}).graph(func() string { return widgetWindow })
}

// flowPath is one whole path: who asked, the model, the account.
type flowPath struct {
	ask, model, account string
	requests            int
}

// topPaths are the window's busiest whole paths (the edges' own, not
// joined from links), served ones only, busiest first.
func topPaths(w *client.Workspace, g *client.FlowGraph, window string, n int) []flowPath {
	if w.Flow == nil || g.Configured {
		return nil
	}
	accountNode := func(e client.FlowEdge) string {
		if id := "c:" + e.Provider + "/" + e.AccountID; g.Node(id) != nil {
			return id
		}
		for _, nd := range g.Cols[client.ColAccount] {
			if nd.Account != nil && nd.Account.Provider == e.Provider && strings.HasSuffix(nd.Account.ID, "/"+e.AccountID) {
				return nd.ID
			}
		}
		return ""
	}
	sum := map[[3]string]int{}
	var order [][3]string
	for _, e := range w.Flow.Windows[window] {
		if e.Refused || e.Requests <= 0 {
			continue
		}
		ask := "a:" + e.Session
		if g.Node(ask) == nil {
			ask = "a:"
		}
		k := [3]string{ask, "m:" + cmp.Or(e.Upstream, e.Model), accountNode(e)}
		if k[2] == "" || g.Node(k[0]) == nil || g.Node(k[1]) == nil {
			continue
		}
		if _, ok := sum[k]; !ok {
			order = append(order, k)
		}
		sum[k] += e.Requests
	}
	out := make([]flowPath, 0, len(order))
	for _, k := range order {
		out = append(out, flowPath{k[0], k[1], k[2], sum[k]})
	}
	slices.SortStableFunc(out, func(a, b flowPath) int { return b.requests - a.requests })
	return out[:min(n, len(out))]
}

// compactGraph is the graph of paths alone: three columns (the route
// column empty), its links summed over the paths.
func compactGraph(g *client.FlowGraph, paths []flowPath) client.FlowGraph {
	var out client.FlowGraph
	nodes := map[string]*client.FlowNode{}
	var ids []string
	links := map[[2]string]*client.FlowLink{}
	var lorder [][2]string
	add := func(id string, req int) {
		if nodes[id] == nil {
			nd := *g.Node(id)
			nd.Requests = 0
			nodes[id] = &nd
			ids = append(ids, id)
		}
		nodes[id].Requests += req
	}
	link := func(from, to string, req int) {
		k := [2]string{from, to}
		if links[k] == nil {
			icon := ""
			if l := slices.IndexFunc(g.Links, func(l client.FlowLink) bool { return l.To == to && !l.Refused }); l >= 0 {
				icon = g.Links[l].Icon
			}
			links[k] = &client.FlowLink{From: from, To: to, Icon: cmp.Or(icon, nodes[to].Icon)}
			lorder = append(lorder, k)
		}
		links[k].Requests += req
	}
	for _, p := range paths {
		add(p.ask, p.requests)
		add(p.model, p.requests)
		add(p.account, p.requests)
		link(p.ask, p.model, p.requests)
		link(p.model, p.account, p.requests)
		out.Requests += p.requests
	}
	for _, id := range ids {
		nd := nodes[id]
		out.Cols[nd.Col] = append(out.Cols[nd.Col], *nd)
	}
	for c := range out.Cols {
		slices.SortStableFunc(out.Cols[c], func(a, b client.FlowNode) int { return b.Requests - a.Requests })
	}
	for _, k := range lorder {
		out.Links = append(out.Links, *links[k])
	}
	return out
}

// The compact diagram's measures.
const (
	miniH   = 24
	miniGap = 6
)

// compactLayout places a compact graph's three columns in W×H, each
// spread over the height.
func compactLayout(g *client.FlowGraph, W, H float32) map[string]*placed {
	cols := []int{client.ColAsk, client.ColModel, client.ColAccount}
	gapX := min(56, max(24, W*.12))
	nodeW := (W - 2*gapX) / 3
	out := map[string]*placed{}
	for i, c := range cols {
		n := float32(len(g.Cols[c]))
		space := max(miniGap, (H-n*miniH)/(n+1))
		y := space
		if n*miniH+(n-1)*miniGap > H {
			y, space = 0, miniGap
		}
		for _, nd := range g.Cols[c] {
			out[nd.ID] = &placed{n: nd, x: float32(i) * (nodeW + gapX), y: y, w: nodeW, h: miniH}
			y += miniH + space
		}
	}
	return out
}

// accountLeft is the percent left of an account's tightest window, -1
// when it has none.
func accountLeft(a *client.Account) int {
	if a == nil {
		return -1
	}
	q, ok := nui.Tightest(a.Windows)
	if !ok || q.Kind == "balance" {
		return -1
	}
	return int(max(0, min(100, 100-q.UsedPercent)) + .5)
}

func routesWidget(p *nui.Page, _ *client.Workspace, ww, hh int) {
	g := widgetGraph(p)
	if ww == 1 && hh == 1 {
		kit.Stat(func() string {
			n := g.Get().Requests
			if n >= 1000 {
				return fmt.Sprintf("%.1fk", float64(n)/1000)
			}
			return strconv.Itoa(n)
		}, s.Color{}, func() string { return nui.T("requests") }, func() string { return nui.T("today") })
		return
	}
	bodyH := float32(hh)*86 + float32(hh-1)*14 - 54
	small := ww >= 4 && hh >= 2 // the flow in small
	most := 50
	if small {
		most = 3 * hh
	}
	paths := func() []flowPath { v := g.Get(); return topPaths(p.Workspace(), &v, widgetWindow, most) }
	ui.Show(func() bool { return len(paths()) == 0 }, func() { kit.WidgetEmpty(p.Phone, nui.T("No requests routed today.")) }, func() {
		if small {
			miniFlow(p, g, paths, float32(ww)*178+float32(ww-1)*14-28, bodyH-4)
			return
		}
		rows := ui.NewMemoFunc(func() []widgetRow { v := g.Get(); return widgetRows(&v, paths(), max(1, int(bodyH/23))) }, slices.Equal)
		ui.For(rows, func(r widgetRow) string { return r.key }, func(r widgetRow) { r.draw(p, ww) })
	})
}

// miniFlow is the paths as the page's diagram in small, H high.
func miniFlow(p *nui.Page, g *ui.Memo[client.FlowGraph], paths func() []flowPath, guess, H float32) {
	stage := ui.Box().Style(s.MinWidth(0), s.Height(H), s.NoShrink(true))
	size := stage.Size()
	lay := ui.NewMemoFunc(func() laid {
		v := g.Get()
		cg := compactGraph(&v, paths())
		W := size.Get().Width
		if W <= 0 {
			W = guess
		}
		at := compactLayout(&cg, W, H)
		return laid{W: W, H: H, at: at, links: ribbons(&cg, at)}
	}, nil)
	stage.Draw(func(pt *ui.Painter, box ui.Rect) {
		for _, r := range lay.Peek().links {
			r.x0, r.x1 = r.x0+box.X, r.x1+box.X
			r.y0, r.y1 = r.y0+box.Y, r.y1+box.Y
			pt.FillPath(r.path(), vendorCol(r.l.Icon).Alpha(.3))
		}
	})
	repaintOn(stage, func() { lay.Get() })
	stage.Children(func() {
		ui.For(func() []string {
			var ids []string
			for id := range lay.Get().at {
				ids = append(ids, id)
			}
			slices.Sort(ids)
			return ids
		}, func(id string) string { return id }, func(id string) {
			miniNode(p, func() placed {
				if pl := lay.Get().at[id]; pl != nil {
					return *pl
				}
				return placed{}
			})
		})
	})
}

// widgetRow is a row of the list, grouped by account, busiest first: the
// account, or (ask) a path to it.
type widgetRow struct {
	key, to          string
	icon, name       string
	n, left          int
	ask, model, mark string
	share            float32
}

func widgetRows(g *client.FlowGraph, paths []flowPath, most int) []widgetRow {
	type group struct {
		id    string
		total int
		paths []flowPath
	}
	var groups []*group
	busiest := 1
	for _, pa := range paths {
		i := slices.IndexFunc(groups, func(gr *group) bool { return gr.id == pa.account })
		if i < 0 {
			i, groups = len(groups), append(groups, &group{id: pa.account})
		}
		groups[i].total += pa.requests
		groups[i].paths = append(groups[i].paths, pa)
		busiest = max(busiest, pa.requests)
	}
	slices.SortStableFunc(groups, func(a, b *group) int { return b.total - a.total })
	var out []widgetRow
	for _, gr := range groups {
		nd := g.Node(gr.id)
		out = append(out, widgetRow{key: gr.id, to: nodeLink(*nd), icon: nd.Icon, name: nodeLabel(*nd), n: gr.total, left: accountLeft(nd.Account)})
		for _, pa := range gr.paths {
			model := g.Node(pa.model)
			out = append(out, widgetRow{key: gr.id + pa.ask + pa.model, ask: nodeLabel(*g.Node(pa.ask)), model: nodeLabel(*model), mark: model.Icon, n: pa.requests, share: float32(pa.requests) / float32(busiest)})
		}
	}
	return out[:min(most, len(out))]
}

// nodeLink is where a click on a node goes: an account's details, else the
// page.
func nodeLink(n client.FlowNode) string {
	if n.Account != nil {
		return "/quotas?account=" + n.Account.ID
	}
	return "/routing"
}

func (r widgetRow) draw(p *nui.Page, ww int) {
	k := nui.Tok()
	if r.ask != "" {
		half := s.Of(s.SingleLine(true), s.Width(0), s.Grow(1), s.MinWidth(0))
		kit.Row().Style(s.Gap(6), s.Padding(0, 4, 0, 28)).Children(func() {
			ui.Text(r.ask).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text), half)
			if ww >= 2 {
				ui.Text(r.model).Style(s.Font(nui.Mono), s.FontSize(nui.FS2xs), s.TextColor(k.Text3), half)
			}
			nui.FillBar(r.share, vendorCol(r.mark), 5).Style(s.Width(46), s.NoShrink(true))
			ui.Text(strconv.Itoa(r.n)).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text2), s.Width(30), s.NoShrink(true), s.TextAlign(s.End))
		})
		return
	}
	kit.ListRow().Style(s.MinHeight(24), s.Padding(2, 4)).Label(r.name).OnClick(func() { p.Go(r.to) }).Children(func() {
		kit.Avatar(r.icon, r.name, 18)
		ui.Text(r.name).Style(s.FontSize(nui.FSSm), s.FontWeight(650), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		kit.Muted(nui.T("{0} requests", r.n)).Style(s.NoShrink(true))
		if r.left >= 0 {
			t := kit.Faint(nui.T("{0}% left", r.left)).Style(s.NoShrink(true))
			if kit.QuotaLevel(r.left) == nui.ToneError {
				t.Style(s.TextColor(nui.ToneFG(nui.ToneError)))
			}
		}
	})
}

// miniNode is a box of the compact diagram: its icon and name, whole in
// its tooltip with its requests; an account opens its details.
func miniNode(p *nui.Page, at func() placed) {
	k := nui.Tok()
	label := func() string { return nodeLabel(at().n) }
	type face struct {
		icon, label string
		mono        bool
		left        int
	}
	kit.Node(false).Style(s.Position(s.Absolute), s.Left(func() float32 { return at().x }), s.Top(func() float32 { return at().y }),
		s.Width(func() float32 { return at().w }), s.Height(func() float32 { return at().h })).Label(label).
		Tooltip(func() string { return label() + " · " + nui.T("{0} requests", at().n.Requests) }).
		OnClick(func() { p.Go(nodeLink(at().n)) }).Children(func() {
		ui.DynamicOn(func() face {
			n := at().n
			return face{n.Icon, nodeLabel(n), n.Col == client.ColModel, accountLeft(n.Account)}
		}, func(f face) {
			if f.icon != "" {
				nui.Logo(f.icon, "", 12)
			}
			t := ui.Text(f.label).Style(s.FontSize(nui.FS2xs), s.FontWeight(550), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			if f.mono {
				t.Style(s.Font(nui.Mono))
			}
			if f.left >= 0 {
				ui.Spacer()
				col := k.Text
				if kit.QuotaLevel(f.left) == nui.ToneError {
					col = nui.ToneFG(nui.ToneError)
				}
				ui.Text(fmt.Sprintf("%d%%", f.left)).Style(s.FontSize(nui.FS2xs), s.FontWeight(650), s.TextColor(col), s.NoShrink(true))
			}
		})
	})
}
