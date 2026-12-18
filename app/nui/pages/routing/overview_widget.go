package routing

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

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
		Icon: "alt_route", Color: ui.Hex("#2f9e7f"), Page: "/routing",
		Sizes: [][2]int{{1, 1}, {2, 2}, {4, 2}, {4, 4}},
		Extra: func(c *ui.Context, p *nui.Page, w *client.Workspace, _, _ int) {
			if g := widgetFold(p, w); g.Requests > 0 {
				kit.Faint(c, nui.T("Today")+" · "+nui.T("{0} requests", g.Requests))
			}
		},
		Draw: routesWidget,
	})
}

// widgetWindow is the time range the widget counts.
const widgetWindow = "today"

// flowPath is one whole path: who asked, the model, the account.
type flowPath struct {
	ask, model, account string
	requests            int
}

// widgetCache is the widget's fold, kept while the workspace is the same.
type widgetCache struct {
	w *client.Workspace
	g client.FlowGraph
}

func widgetFold(p *nui.Page, w *client.Workspace) *client.FlowGraph {
	cache := nui.StateOf(p.App, "pages.routing.widget", func() *widgetCache { return &widgetCache{} })
	if cache.w != w {
		cache.w, cache.g = w, client.FoldFlow(w, widgetWindow)
	}
	return &cache.g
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

func routesWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	k := nui.Tok(c)
	g := widgetFold(p, w)
	if ww == 1 && hh == 1 {
		n := fmt.Sprint(g.Requests)
		if g.Requests >= 1000 {
			n = fmt.Sprintf("%.1fk", float64(g.Requests)/1000)
		}
		kit.Stat(c, n, ui.Color{}, nui.T("requests"), nui.T("today"))
		return
	}
	bodyH := float32(hh)*86 + float32(hh-1)*14 - 54
	if ww >= 4 && hh >= 2 {
		paths := topPaths(w, g, widgetWindow, 3*hh)
		if len(paths) == 0 {
			kit.WidgetEmpty(c, p.Phone, nui.T("No requests routed today."))
			return
		}
		cg := compactGraph(g, paths)
		stage := ui.Box(c).MinWidth(0).Height(bodyH - 4).Shrink(0)
		W := nui.Room(stage, "routing.widget", 0)
		if W <= 0 {
			W = float32(ww)*178 + float32(ww-1)*14 - 28
		}
		at := compactLayout(&cg, W, bodyH-4)
		rs := ribbons(&cg, at)
		stage.Draw(func(pt *ui.Painter, box ui.Rect) {
			for _, r := range rs {
				r.x0, r.x1 = r.x0+box.X, r.x1+box.X
				r.y0, r.y1 = r.y0+box.Y, r.y1+box.Y
				pt.FillPath(r.path(), vendorCol(k, r.l.Icon).Alpha(.3))
			}
		})
		stage.Children(func() {
			for _, col := range cg.Cols {
				for _, n := range col {
					miniNode(c.Key("w"+n.ID), p, at[n.ID])
				}
			}
		})
		return
	}
	// The list, grouped by account, busiest first.
	paths := topPaths(w, g, widgetWindow, 50)
	if len(paths) == 0 {
		kit.WidgetEmpty(c, p.Phone, nui.T("No requests routed today."))
		return
	}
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
			groups = append(groups, &group{id: pa.account})
			i = len(groups) - 1
		}
		groups[i].total += pa.requests
		groups[i].paths = append(groups[i].paths, pa)
		busiest = max(busiest, pa.requests)
	}
	slices.SortStableFunc(groups, func(a, b *group) int { return b.total - a.total })
	capN := max(1, int(bodyH/23))
	shown := 0
	for _, gr := range groups {
		if shown >= capN {
			break
		}
		nd := g.Node(gr.id)
		shown++
		row := kit.ListRow(c.Key(gr.id)).MinHeight(24).Padding(2, 4).Label(nodeLabel(*nd))
		if row.Clicked() {
			if nd.Account != nil {
				p.Go("/quotas?account=" + nd.Account.ID)
			} else {
				p.Go("/routing")
			}
		}
		row.Children(func() {
			kit.Avatar(c, nd.Icon, nodeLabel(*nd), 18)
			ui.Text(c, nodeLabel(*nd)).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			kit.Muted(c, nui.T("{0} requests", gr.total)).Shrink(0)
			if left := accountLeft(nd.Account); left >= 0 {
				t := kit.Faint(c, nui.T("{0}% left", left)).Shrink(0)
				if kit.QuotaLevel(left) == nui.ToneError {
					t.TextColor(nui.ToneFG(c, nui.ToneError))
				}
			}
		})
		for _, pa := range gr.paths {
			if shown >= capN {
				break
			}
			shown++
			ask, model := g.Node(pa.ask), g.Node(pa.model)
			kit.Row(c.Key(gr.id + pa.ask + pa.model)).Gap(6).PaddingLeft(28).PaddingRight(4).Children(func() {
				ui.Text(c, nodeLabel(*ask)).FontSize(nui.FSXs).TextColor(k.Text).SingleLine().Width(0).Grow(1).MinWidth(0)
				if ww >= 2 {
					ui.Text(c, nodeLabel(*model)).Font(nui.Mono).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine().Width(0).Grow(1).MinWidth(0)
				}
				nui.FillBar(c, float32(pa.requests)/float32(busiest), vendorCol(k, model.Icon), 5).Width(46).Shrink(0)
				ui.Text(c, fmt.Sprint(pa.requests)).FontSize(nui.FSXs).TextColor(k.Text2).Width(30).Shrink(0).TextAlign(ui.End)
			})
		}
	}
}

// miniNode is a box of the compact diagram: its icon and name, whole in
// its tooltip with its requests; an account opens its details.
func miniNode(c *ui.Context, p *nui.Page, pl *placed) {
	k := nui.Tok(c)
	n := pl.n
	label := nodeLabel(n)
	b := kit.Node(c, false).Absolute().Left(pl.x).Top(pl.y).Size(pl.w, pl.h).Label(label).
		Tooltip(label + " · " + nui.T("{0} requests", n.Requests))
	if b.Clicked() {
		if n.Account != nil {
			p.Go("/quotas?account=" + n.Account.ID)
		} else {
			p.Go("/routing")
		}
	}
	b.Children(func() {
		if n.Icon != "" {
			nui.Logo(c, n.Icon, "", 12)
		}
		t := ui.Text(c, label).FontSize(nui.FS2xs).FontWeight(550).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
		if n.Col == client.ColModel {
			t.Font(nui.Mono)
		}
		if left := accountLeft(n.Account); left >= 0 {
			ui.Spacer(c)
			pc := ui.Text(c, fmt.Sprintf("%d%%", left)).FontSize(nui.FS2xs).FontWeight(650).TextColor(k.Text).Shrink(0)
			if kit.QuotaLevel(left) == nui.ToneError {
				pc.TextColor(nui.ToneFG(c, nui.ToneError))
			}
		}
	})
}
