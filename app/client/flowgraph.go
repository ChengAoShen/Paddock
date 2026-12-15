package client

import (
	"slices"
	"strings"
	"time"
)

// The Routing page's flow, folded from the gateway's counts (Flow): who
// asks → the group or model asked → the model that answered → the
// account, each link as thick as its share of the window's requests.
// With no traffic in the window it is drawn from the configuration alone
// (Configured), faintly, so the page is never blank.

// Flow columns.
const (
	ColAsk = iota
	ColRoute
	ColModel
	ColAccount
)

// FlowNode is a box of the flow.
type FlowNode struct {
	ID    string // "a:<session>", "r:<asked>", "m:<model>", "c:<account id>"
	Col   int
	Label string
	Sub   string // the program of an asker; the provider of a model
	Icon  string
	// Session is an asker's conversation (empty for the folded rest);
	// Program its agent program.
	Session, Program string
	Group            string // a route node's group id ("" for a model asked)
	Automatic        bool
	Account          *Account // an account node's account
	Requests, Errors int
	Refused          int // requests it passed on (an account that refused)
	Tokens           int64
	CostUSD          float64
	Faint            bool // drawn from the configuration, no traffic
}

// FlowLink is the requests between two nodes.
type FlowLink struct {
	From, To string
	Requests int
	Tokens   int64
	CostUSD  float64
	// Refused: requests the account refused and passed on (a failover):
	// drawn dashed, Reasons saying why.
	Refused bool
	Reasons []string
	// Tiers counts a difficulty group's requests by tier.
	Tiers map[string]int
	Icon  string // the vendor that served the most of it: its colour
	Faint bool
	// Direct: a direct conversation on the account (0.0.22), past the
	// gateway: Paddock knows which account it started on, not each of its
	// requests, so the link has no numbers.
	Direct bool
}

// FlowGraph is the flow of one window.
type FlowGraph struct {
	Cols     [4][]FlowNode
	Links    []FlowLink
	Requests int
	Tokens   int64
	CostUSD  float64
	Refused  int
	// Configured: no traffic in the window; drawn from the setup alone.
	Configured bool
}

// FlowWindows are the flow's windows, in order.
var FlowWindows = []string{"5m", "1h", "today"}

// maxAskers bounds the askers shown; the rest fold into one node.
const maxAskers = 8

// Node is the node id, nil when not drawn.
func (g *FlowGraph) Node(id string) *FlowNode {
	for c := range g.Cols {
		for i := range g.Cols[c] {
			if g.Cols[c][i].ID == id {
				return &g.Cols[c][i]
			}
		}
	}
	return nil
}

// accountFor is the workspace account a flow edge names.
func accountFor(w *Workspace, provider, id string) *Account {
	for i := range w.Accounts {
		a := &w.Accounts[i]
		if a.ID == provider+"/"+id {
			return a
		}
	}
	for i := range w.Accounts {
		a := &w.Accounts[i]
		if a.Provider == provider && strings.HasSuffix(a.ID, "/"+id) {
			return a
		}
	}
	return nil
}

// FoldFlow folds w's flow for window into the graph; a window with no
// traffic gives the configuration's graph.
// NoAccountLabel names the flow's box for requests no account took.
const NoAccountLabel = "No account took them"

func FoldFlow(w *Workspace, window string) FlowGraph {
	g := foldFlow(w, window)
	addDirect(w, &g)
	return g
}

// addDirect draws w's direct conversations on g: each from its asker
// straight to the account it runs on, past the routes and models of the
// gateway (Direct links).
func addDirect(w *Workspace, g *FlowGraph) {
	for _, a := range w.Agents {
		if !a.Direct || a.Account == nil || a.Account.Key == "" || !liveStatus(a.Status) {
			continue
		}
		aid := "a:" + a.ID
		if g.Node(aid) == nil {
			g.Cols[ColAsk] = append(g.Cols[ColAsk], FlowNode{ID: aid, Col: ColAsk, Label: a.Name, Sub: a.ProgramName, Icon: a.Icon,
				Session: a.ID, Program: a.Program})
		}
		cid := "c:" + a.Account.Key
		icon := a.Icon
		if n := g.Node(cid); n != nil {
			n.Faint = false // in use, though the gateway counted nothing
			icon = nonEmpty(n.Icon, icon)
		} else {
			n := FlowNode{ID: cid, Col: ColAccount, Label: nonEmpty(a.Account.Label, a.Account.Key), Icon: icon, Sub: a.Account.Kind}
			if acct := accountByID(w, a.Account.Key); acct != nil {
				ac := *acct
				n.Account, n.Label, n.Icon = &ac, ac.Label, ac.Icon
			}
			g.Cols[ColAccount] = append(g.Cols[ColAccount], n)
		}
		g.Links = append(g.Links, FlowLink{From: aid, To: cid, Direct: true, Icon: icon})
	}
}

// liveStatus: a conversation of status has its program running.
func liveStatus(s Status) bool {
	switch s {
	case StatusRunning, StatusIdle, StatusWaiting:
		return true
	}
	return false
}

// accountByID is w's account with id ("provider/account").
func accountByID(w *Workspace, id string) *Account {
	for i := range w.Accounts {
		if w.Accounts[i].ID == id {
			return &w.Accounts[i]
		}
	}
	return nil
}

func foldFlow(w *Workspace, window string) FlowGraph {
	var edges []FlowEdge
	if w.Flow != nil {
		edges = w.Flow.Windows[window]
	}
	if len(edges) == 0 {
		return configuredFlow(w)
	}
	var g FlowGraph
	nodes := map[string]*FlowNode{}
	var order []string
	node := func(id string, col int, make func(*FlowNode)) *FlowNode {
		if n, ok := nodes[id]; ok {
			return n
		}
		n := &FlowNode{ID: id, Col: col}
		make(n)
		nodes[id] = n
		order = append(order, id)
		return n
	}
	links := map[[2]string]*FlowLink{}
	var lorder [][2]string
	vendorUse := map[[2]string]map[string]int{}
	link := func(from, to string, e FlowEdge, icon string) {
		k := [2]string{from, to}
		if e.Refused {
			k = [2]string{from, to + "|refused"}
		}
		l, ok := links[k]
		if !ok {
			l = &FlowLink{From: from, To: to, Refused: e.Refused}
			links[k] = l
			lorder = append(lorder, k)
		}
		l.Requests += e.Requests
		l.Tokens += e.InputTokens + e.OutputTokens
		l.CostUSD += e.CostUSD
		if e.Refused && e.Reason != "" && !slices.Contains(l.Reasons, e.Reason) {
			l.Reasons = append(l.Reasons, e.Reason)
		}
		if e.Tier != "" && !e.Refused {
			if l.Tiers == nil {
				l.Tiers = map[string]int{}
			}
			l.Tiers[e.Tier] += e.Requests
		}
		if vendorUse[k] == nil {
			vendorUse[k] = map[string]int{}
		}
		vendorUse[k][icon] += e.Requests
	}
	agents := map[string]*Agent{}
	for i := range w.Agents {
		agents[w.Agents[i].ID] = &w.Agents[i]
	}
	// The Secretary Bot's conversation is in no list of agents: its
	// requests read "Another conversation".
	if sec := w.Secretary; sec != nil && sec.Session != "" && agents[sec.Session] == nil {
		prog := sec.Agent
		a := &Agent{ID: sec.Session, Name: Zh("Secretary Bot"), Role: RoleSecretary, Program: prog, ProgramName: prog, Icon: IconFor(prog)}
		for _, pr := range w.Programs {
			if pr.ID == prog {
				a.ProgramName, a.Icon = nonEmpty(pr.Name, prog), nonEmpty(pr.Icon, a.Icon)
			}
		}
		agents[sec.Session] = a
	}
	// The busiest askers each get a node; the rest fold into one.
	perAsker := map[string]int{}
	for _, e := range edges {
		if !e.Refused {
			perAsker[e.Session] += e.Requests
		}
	}
	askers := make([]string, 0, len(perAsker))
	for s := range perAsker {
		askers = append(askers, s)
	}
	slices.SortFunc(askers, func(a, b string) int {
		if perAsker[a] != perAsker[b] {
			return perAsker[b] - perAsker[a]
		}
		return strings.Compare(a, b)
	})
	shown := map[string]bool{}
	for i, s := range askers {
		if i < maxAskers-1 || len(askers) == maxAskers {
			shown[s] = true
		}
	}
	for _, e := range edges {
		icon := IconFor(e.Provider, e.Upstream)
		// who asked
		aid := "a:" + e.Session
		if !shown[e.Session] {
			aid = "a:"
		}
		an := node(aid, ColAsk, func(n *FlowNode) {
			switch ag := agents[e.Session]; {
			case aid == "a:":
				n.Label = "Other conversations"
			case ag != nil:
				n.Label, n.Sub, n.Icon, n.Session, n.Program = ag.Name, ag.ProgramName, ag.Icon, ag.ID, ag.Program
			case e.Session == "":
				n.Label = "Outside Paddock"
			default:
				n.Label, n.Session = "Another conversation", e.Session
			}
		})
		// what was asked
		rid := "r:" + e.Model
		rn := node(rid, ColRoute, func(n *FlowNode) {
			n.Label = e.Model
			if id, ok := strings.CutPrefix(e.Model, "group/"); ok {
				n.Group = id
				n.Automatic = IsAutomaticGroup(e.Model)
				for _, gr := range w.Groups {
					if gr.ID == id {
						n.Automatic = gr.Automatic
					}
				}
			} else {
				n.Icon = IconFor(e.Model)
			}
		})
		// the model that answered
		upstream := e.Upstream
		if upstream == "" {
			upstream = e.Model
		}
		mid := "m:" + upstream
		mn := node(mid, ColModel, func(n *FlowNode) {
			n.Label, n.Icon, n.Sub = upstream, icon, e.Provider
		})
		// the account
		acct := accountFor(w, e.Provider, e.AccountID)
		cid := "c:" + e.Provider + "/" + e.AccountID
		if acct != nil {
			cid = "c:" + acct.ID
		}
		cn := node(cid, ColAccount, func(n *FlowNode) {
			n.Label, n.Icon, n.Sub = e.Account, icon, e.Provider
			if acct != nil {
				a := *acct
				n.Account, n.Label, n.Icon = &a, a.Label, a.Icon
			}
			if n.Label == "" {
				n.Label = e.Provider
			}
			if n.Label == "" {
				// No account took them (a model no subscription serves):
				// said so, not a nameless box that looks served.
				n.Label = NoAccountLabel
			}
		})
		tokens := e.InputTokens + e.OutputTokens
		if e.Refused {
			cn.Refused += e.Requests
			g.Refused += e.Requests
		} else {
			for _, n := range []*FlowNode{an, rn, mn, cn} {
				n.Requests += e.Requests
				n.Errors += e.Errors
				n.Tokens += tokens
				n.CostUSD += e.CostUSD
			}
			g.Requests += e.Requests
			g.Tokens += tokens
			g.CostUSD += e.CostUSD
			link(aid, rid, e, icon)
		}
		link(rid, mid, e, icon)
		link(mid, cid, e, icon)
	}
	for _, id := range order {
		n := nodes[id]
		g.Cols[n.Col] = append(g.Cols[n.Col], *n)
	}
	// The pool's other accounts, unused in the window, after the used.
	for _, a := range w.Accounts {
		if _, ok := nodes["c:"+a.ID]; !ok {
			ac := a
			g.Cols[ColAccount] = append(g.Cols[ColAccount], FlowNode{ID: "c:" + a.ID, Col: ColAccount, Label: a.Label, Icon: a.Icon,
				Sub: a.Provider, Account: &ac, Faint: true})
		}
	}
	sortCol(&g, ColAsk, func(a, b FlowNode) int {
		if a.ID == "a:" || b.ID == "a:" { // the folded rest last
			return boolInt(a.ID == "a:") - boolInt(b.ID == "a:")
		}
		if a.Program != b.Program {
			return strings.Compare(a.Program, b.Program)
		}
		return b.Requests - a.Requests
	})
	sortCol(&g, ColRoute, func(a, b FlowNode) int {
		if a.Automatic != b.Automatic {
			return boolInt(b.Automatic) - boolInt(a.Automatic)
		}
		return b.Requests - a.Requests
	})
	sortCol(&g, ColModel, func(a, b FlowNode) int { return b.Requests - a.Requests })
	sortCol(&g, ColAccount, func(a, b FlowNode) int {
		if a.Faint != b.Faint {
			return boolInt(a.Faint) - boolInt(b.Faint)
		}
		return b.Requests + b.Refused - a.Requests - a.Refused
	})
	for _, k := range lorder {
		l := links[k]
		best := 0
		for icon, n := range vendorUse[k] {
			if n > best || n == best && icon < l.Icon {
				l.Icon, best = icon, n
			}
		}
		g.Links = append(g.Links, *l)
	}
	return g
}

func sortCol(g *FlowGraph, col int, cmp func(a, b FlowNode) int) {
	slices.SortStableFunc(g.Cols[col], cmp)
}

// configuredFlow is the flow the setup would make: each program's default
// model or group, the groups' first models, the accounts that serve them.
func configuredFlow(w *Workspace) FlowGraph {
	g := FlowGraph{Configured: true}
	seen := map[string]bool{}
	add := func(n FlowNode) {
		if seen[n.ID] {
			return
		}
		seen[n.ID] = true
		n.Faint = true
		g.Cols[n.Col] = append(g.Cols[n.Col], n)
	}
	linked := map[[2]string]bool{}
	link := func(from, to, icon string) {
		if from == to || linked[[2]string{from, to}] {
			return
		}
		linked[[2]string{from, to}] = true
		g.Links = append(g.Links, FlowLink{From: from, To: to, Icon: icon, Faint: true})
	}
	groupOf := map[string]Group{}
	for _, gr := range w.Groups {
		groupOf["group/"+gr.ID] = gr
	}
	// models a ref is served by first: a group's picks or first members
	var firsts func(ref string, depth int) []string
	firsts = func(ref string, depth int) []string {
		gr, ok := groupOf[ref]
		if !ok || depth > 3 {
			return []string{ref}
		}
		var out []string
		if len(gr.Picks) > 0 {
			for _, t := range []string{"light", "standard", "heavy", ""} {
				if p := gr.Picks[t]; p != "" && !slices.Contains(out, p) {
					out = append(out, p)
				}
			}
			return out
		}
		if gr.Tiers != nil {
			for _, t := range []string{"light", "standard", "heavy"} {
				if r := gr.Tiers.Ref(t); r != "" {
					out = append(out, firsts(r, depth+1)...)
				}
			}
			return out
		}
		return gr.Models[:min(len(gr.Models), 2)]
	}
	routeNode := func(ref string) string {
		id := "r:" + ref
		n := FlowNode{ID: id, Col: ColRoute, Label: ref}
		if gid, ok := strings.CutPrefix(ref, "group/"); ok {
			n.Group, n.Automatic = gid, groupOf[ref].Automatic
		} else {
			n.Icon = IconFor(ref)
		}
		add(n)
		for _, m := range firsts(ref, 0) {
			pid, model, ok := strings.Cut(m, "/")
			if !ok {
				model = m
			}
			icon := IconFor(pid, model)
			add(FlowNode{ID: "m:" + model, Col: ColModel, Label: model, Icon: icon, Sub: pid})
			link(id, "m:"+model, icon)
			for _, a := range w.Accounts {
				if ok && a.Provider == pid {
					link("m:"+model, "c:"+a.ID, icon)
				}
			}
		}
		return id
	}
	for _, p := range w.Programs {
		model := w.Defaults[p.ID].Model
		if !p.Installed || model == "" {
			continue
		}
		aid := "a:prog:" + p.ID
		add(FlowNode{ID: aid, Col: ColAsk, Label: p.Name, Icon: p.Icon, Program: p.ID})
		ref := model
		if !strings.Contains(ref, "/") {
			// a bare model: the account whose provider lists it is unknown
			// here; drawn to the model alone
			add(FlowNode{ID: "r:" + ref, Col: ColRoute, Label: ref, Icon: IconFor(ref)})
			link(aid, "r:"+ref, IconFor(ref))
			add(FlowNode{ID: "m:" + ref, Col: ColModel, Label: ref, Icon: IconFor(ref)})
			link("r:"+ref, "m:"+ref, IconFor(ref))
			for _, a := range w.Accounts {
				if a.Icon == IconFor(ref) {
					link("m:"+ref, "c:"+a.ID, a.Icon)
				}
			}
			continue
		}
		link(aid, routeNode(ref), IconFor(ref))
	}
	for _, gr := range w.Groups {
		if gr.Automatic {
			routeNode("group/" + gr.ID)
		}
	}
	for _, a := range w.Accounts {
		ac := a
		add(FlowNode{ID: "c:" + a.ID, Col: ColAccount, Label: a.Label, Icon: a.Icon, Sub: a.Provider, Account: &ac})
	}
	sortCol(&g, ColRoute, func(a, b FlowNode) int { return boolInt(b.Automatic) - boolInt(a.Automatic) })
	// links to accounts the setup names but the pool lacks are dropped
	g.Links = slices.DeleteFunc(g.Links, func(l FlowLink) bool { return !seen[l.From] || !seen[l.To] })
	return g
}

// Decisions are the last n routed requests through node id, newest first.
func Decisions(w *Workspace, id string, n int) []RouteEntry {
	var out []RouteEntry
	for _, r := range w.RouteLog {
		if len(out) >= n {
			break
		}
		if throughNode(r, id) {
			out = append(out, r)
		}
	}
	return out
}

// throughNode says whether route entry r went through node id.
func throughNode(r RouteEntry, id string) bool {
	kind, v, _ := strings.Cut(id, ":")
	asked, _, _ := strings.Cut(r.Model, " → ")
	switch kind {
	case "a":
		return v != "" && r.Session == v
	case "r":
		return asked == v
	case "m":
		up := r.Upstream
		if up == "" {
			up = asked
		}
		return up == v
	case "c":
		return v == r.Provider+"/"+r.AccountID || strings.HasSuffix(v, "/"+r.AccountID) && r.AccountID != ""
	}
	return false
}

// LinkDecisions are the last n routed requests along link l.
func LinkDecisions(w *Workspace, l FlowLink, n int) []RouteEntry {
	var out []RouteEntry
	for _, r := range w.RouteLog {
		if len(out) >= n {
			break
		}
		if throughNode(r, l.From) && throughNode(r, l.To) {
			out = append(out, r)
		}
	}
	return out
}

// Current treats a reading whose window has renewed as unused until refreshed.
func (w QuotaWindow) Current(now time.Time) QuotaWindow {
	if w.Kind != "balance" && !w.ResetAt.IsZero() && !w.ResetAt.After(now) {
		w.UsedPercent, w.ResetAt, w.Used = 0, time.Time{}, 0
	}
	return w
}

// TightestQuota returns the account's fullest current non-balance window.
func TightestQuota(a *Account, now time.Time) (QuotaWindow, bool) {
	return TightestQuotaIn(a, now, "")
}

// TightestQuotaIn is TightestQuota among the windows of one kind (5h,
// week). An account with no window of that kind, or kind "", counts all
// of them.
func TightestQuotaIn(a *Account, now time.Time, kind string) (QuotaWindow, bool) {
	if kind != "" && !slices.ContainsFunc(a.Windows, func(w QuotaWindow) bool { return w.Kind == kind }) {
		kind = ""
	}
	best := QuotaWindow{UsedPercent: -1}
	for _, w := range a.Windows {
		if w.Kind == "balance" || kind != "" && w.Kind != kind {
			continue
		}
		w = w.Current(now)
		if w.UsedPercent > best.UsedPercent {
			best = w
		}
	}
	return best, best.UsedPercent >= 0
}

// Resting says whether an account is resting (used up or failing) now.
// One used up that goes on on its credits is not.
func Resting(a *Account, now time.Time) bool {
	if a.RestUntil.After(now) {
		return true
	}
	if a.OnCredits() {
		return false
	}
	window, ok := TightestQuota(a, now)
	return ok && window.UsedPercent >= 100
}
