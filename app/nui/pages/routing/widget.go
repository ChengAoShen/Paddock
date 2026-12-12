package routing

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Overview's "Where requests go" (PLAN-整修 2.3): the page's flow in
// small, who asks → the model → the account that paid, today's busiest
// paths only, each link as thick as its requests. Its nodes come from the
// page's own fold (client.FoldFlow) and are drawn with its ribbons; the
// route column is left out.

func init() {
	nui.RegisterWidget(nui.WidgetDef{Kind: "routing", Title: func() string { return nui.T("Where requests go") },
		Route: func(*client.Workspace) string { return "/routing" },
		Body:  flowWidget})
}

// widgetWindow is the time range the widget counts.
const widgetWindow = "today"

// widgetPaths is how many paths a widget of this size draws.
func widgetPaths(s nui.WidgetSize) int {
	switch s {
	case nui.WidgetSmall:
		return 3
	case nui.WidgetLarge:
		return 8
	case nui.WidgetFull:
		return 12
	}
	return 5
}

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
		up := e.Upstream
		if up == "" {
			up = e.Model
		}
		k := [3]string{ask, "m:" + up, accountNode(e)}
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
			if icon == "" {
				icon = nodes[to].Icon
			}
			links[k] = &client.FlowLink{From: from, To: to, Icon: icon}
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
	miniH   = 26
	miniGap = 6
)

// compactLayout places a compact graph's three columns in W, each centred
// on the tallest.
func compactLayout(g *client.FlowGraph, W float32) (map[string]*placed, float32) {
	cols := []int{client.ColAsk, client.ColModel, client.ColAccount}
	gapX := min(56, max(24, W*.12))
	nodeW := (W - 2*gapX) / 3
	tall := float32(0)
	for _, c := range cols {
		tall = max(tall, float32(len(g.Cols[c]))*(miniH+miniGap)-miniGap)
	}
	out := map[string]*placed{}
	for i, c := range cols {
		colH := float32(len(g.Cols[c]))*(miniH+miniGap) - miniGap
		y := (tall - colH) / 2
		for _, n := range g.Cols[c] {
			out[n.ID] = &placed{n: n, x: float32(i) * (nodeW + gapX), y: y, w: nodeW, h: miniH}
			y += miniH + miniGap
		}
	}
	return out, max(tall, 0)
}

// flowWidget is the widget's body: the time range and its requests, the
// small diagram, or one sentence when nothing was routed.
func flowWidget(c *ui.Context, p *nui.Page, w *client.Workspace, size nui.WidgetSize) {
	k := nui.Tok(c)
	cache := nui.StateOf(p.App, "pages.routing.widget", func() *widgetCache { return &widgetCache{} })
	if cache.w != w {
		cache.w, cache.g = w, client.FoldFlow(w, widgetWindow)
	}
	paths := topPaths(w, &cache.g, widgetWindow, widgetPaths(size))
	if len(paths) == 0 {
		nui.WidgetEmpty(c, nui.T("No requests routed today."))
		return
	}
	g := compactGraph(&cache.g, paths)
	ui.Text(c, nui.T("Today")+" · "+nui.T("{0} requests", cache.g.Requests)+" · "+nui.T("busiest {0}", len(paths))).
		FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
	stage := ui.Box(c).MinWidth(0).MarginTop(6)
	W := nui.Room(stage, "routing.widget", 40)
	if W <= 0 {
		W = 340
	}
	at, H := compactLayout(&g, W)
	rs := ribbons(&g, at)
	stage.Height(H)
	stage.Draw(func(pt *ui.Painter, box ui.Rect) {
		for _, r := range rs {
			r.x0, r.x1 = r.x0+box.X, r.x1+box.X
			r.y0, r.y1 = r.y0+box.Y, r.y1+box.Y
			pt.FillPath(r.path(), vendorCol(k, r.l.Icon).Alpha(.4))
		}
	})
	stage.Children(func() {
		for _, col := range g.Cols {
			for _, n := range col {
				miniNode(c.Key(fmt.Sprint("w", n.ID)), at[n.ID])
			}
		}
	})
}

// miniNode is a box of the compact diagram: its icon and name, whole in
// its tooltip with its requests.
func miniNode(c *ui.Context, pl *placed) {
	k := nui.Tok(c)
	n := pl.n
	label := nodeLabel(n)
	ui.Row(c).Absolute().Left(pl.x).Top(pl.y).Size(pl.w, pl.h).Padding(0, 7).Gap(5).Radius(7).AlignItems(ui.Center).
		Background(k.SheetBG.Alpha(.92)).Border(1, k.GlassBorder).
		Tooltip(label + " · " + nui.T("{0} requests", n.Requests)).Children(func() {
		if n.Icon != "" {
			nui.Logo(c, n.Icon, "", 12)
		}
		t := ui.Text(c, label).FontSize(nui.FS2xs).FontWeight(550).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
		if n.Col == client.ColModel {
			t.Font(nui.Mono)
		}
	})
}
