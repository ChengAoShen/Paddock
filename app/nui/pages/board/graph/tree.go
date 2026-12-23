package graph

import (
	"slices"
	"sort"

	"paddock/app/client"
)

// treeBlock is one task's team: its tree, or its summary card when folded.
func treeBlock(inp *Input, tid string, list []*client.Agent, rk string, show map[string]bool, task *client.Task, closeAll bool, desired *[]string) *block {
	approvals := inp.Approvals
	sp := spacingOf(inp.Spacing)
	lr := inp.Dir != "tb"
	// A tree can show in several regions (a team across machines, grouped
	// by machine): its key names the region; folding and pinning go by the
	// task.
	base := "t:" + tid
	tk := base
	if inp.GroupBy != ByProject && inp.GroupBy != "" {
		tk = base + "@" + rk
	}
	devOf := func(a *client.Agent) string {
		if a == nil {
			return ""
		}
		if a.Device != "" {
			return a.Device
		}
		return inp.Hub
	}
	B := &block{}
	anyLively, drafting := false, false
	for _, a := range list {
		drafting = drafting || a.Draft // a tree being set up stays open (drafts.go)
		anyLively = anyLively || Lively(a, approvals) || a.Draft
	}
	var dflt bool
	switch {
	case inp.Base == "open":
		dflt = true
	case inp.Base == "closed":
		dflt = false
	case closeAll:
		// a big project shows summaries, but not of the draft the person
		// sets up: its card would go from under them when it got a folder
		dflt = drafting
	default:
		dflt = anyLively
	}
	members := 0
	for _, a := range list {
		if a.Role != client.RoleSubagent && a.BgTask == "" {
			members++
		}
	}
	solo := members <= 1 && !drafting // a draft's tree keeps its head, with Launch
	open, ok := inp.Fold["g:"+base]
	if !ok || solo {
		open = dflt || solo
	}
	title := tid
	if task != nil {
		title = task.Title
	}
	if n := inp.Names["t:"+tid]; n != "" {
		title = n
	}
	tree := &Group{Key: tk, Level: "tree", Title: title, Status: statusOf(list, approvals), Collapsed: !open,
		Agents: list, TaskID: tid, Pinned: slices.Contains(inp.PinTop, base), Solo: solo}
	for _, a := range list {
		tree.Approvals += approvals[a.ID]
		tree.Cost += a.CostUSD
	}
	B.groups = append(B.groups, tree)
	if !open {
		s := Size[KindSummary]
		B.nodes = append(B.nodes, &Node{ID: "sum:" + tk, Kind: KindSummary, W: s[0], H: s[1], Group: rk, Sum: tk})
		tree.W, tree.H = s[0], s[1]
		B.maxX, B.maxY = s[0], s[1]
		return B
	}

	// A loop's rounds chain one after another; past the last two, the
	// finished earlier ones fold into a "+N rounds" chip at the chain's head.
	var rounds []*client.Agent
	for _, a := range list {
		if a.Iteration > 0 {
			rounds = append(rounds, a)
		}
	}
	sort.SliceStable(rounds, func(i, j int) bool { return rounds[i].Iteration < rounds[j].Iteration })
	roundsOpen, ok := inp.Fold["l:"+base]
	if !ok {
		roundsOpen = inp.Base == "open"
	}
	var folded []*client.Agent
	if !roundsOpen && len(rounds) > 3 {
		for _, a := range rounds[:len(rounds)-2] {
			if finished(a.Status) && !Lively(a, approvals) {
				folded = append(folded, a)
			}
		}
	}
	foldedIDs := map[string]bool{}
	for _, a := range folded {
		foldedIDs[a.ID] = true
	}
	if len(folded) > 0 {
		var kept []*client.Agent
		for _, a := range list {
			if !foldedIDs[a.ID] {
				kept = append(kept, a)
			}
		}
		list = kept
	}

	// The team's advisor is no part of the tree: it goes beside the lead
	// (below it left to right, to its right top down), after the tree is
	// laid out. Without its lead here, it is a card of its own.
	var advisors []*client.Agent
	if w := working(list); len(w) < len(list) {
		for _, a := range list {
			if IsAdvisor(a) {
				advisors = append(advisors, a)
			}
		}
		list = w
	}
	inGroup := map[string]bool{}
	for _, a := range list {
		inGroup[a.ID] = true
	}
	lead := ""
	if task != nil && task.Lead != "" && inGroup[task.Lead] {
		lead = task.Lead
	} else {
		for _, a := range list {
			if a.Role == client.RoleLead {
				lead = a.ID
				break
			}
		}
	}
	if lead == "" {
		list = append(list, advisors...)
		advisors = nil
	}
	parentOf := func(a *client.Agent) string {
		if a.ParentID != "" && inGroup[a.ParentID] && a.ParentID != a.ID {
			return a.ParentID
		}
		if lead != "" && a.ID != lead && a.Role != client.RoleLead {
			return lead
		}
		return ""
	}
	var kidsOf ordered[*client.Agent]
	var roots []*client.Agent
	for _, a := range list {
		if p := parentOf(a); p != "" {
			kidsOf.add(p, a)
		} else {
			roots = append(roots, a)
		}
	}
	leadness := func(a *client.Agent) int {
		if a.Role == client.RoleLead {
			return 0
		}
		return 1
	}
	sort.SliceStable(roots, func(i, j int) bool {
		a, b := roots[i], roots[j]
		if a.ID == lead {
			return b.ID != lead
		}
		if b.ID == lead {
			return false
		}
		return leadness(a) < leadness(b)
	})
	kindOf := func(a *client.Agent, root bool) NodeKind {
		switch {
		case a.Role == client.RoleSubagent:
			return KindSub
		case IsAdvisor(a):
			return KindAdvisor
		case root && (a.Role == client.RoleLead || a.ID == lead):
			return KindLead
		}
		return KindWorker
	}
	seen := map[string]bool{}
	keyedA := func(a *client.Agent) keyed { return keyedAgent(a, approvals) }
	var build func(a *client.Agent, root bool, depth int) *tnode
	build = func(a *client.Agent, root bool, depth int) *tnode {
		seen[a.ID] = true
		kind := kindOf(a, root)
		s := Size[kind]
		parent := ""
		if !root {
			parent = parentOf(a)
		}
		_, pinned := inp.Offsets[a.ID]
		n := &Node{ID: a.ID, Kind: kind, W: s[0], H: s[1], Group: rk, Agent: a, Parent: parent, Ghost: show[a.ID], Pinned: pinned}
		node := &tnode{n: n, depth: depth}
		var kids []*client.Agent
		for _, k := range kidsOf.m[a.ID] {
			if !seen[k.ID] {
				kids = append(kids, k)
			}
		}
		// Sub-agents fold: by default the finished ones go into the chip.
		var subs []*client.Agent
		for _, k := range kids {
			if k.Role == client.RoleSubagent {
				subs = append(subs, k)
			}
		}
		ov, hasOv := inp.Fold["a:"+a.ID]
		if !hasOv {
			switch inp.Base {
			case "open":
				ov, hasOv = true, true
			case "closed":
				ov, hasOv = false, true
			}
		}
		shownSubs := map[string]bool{}
		for _, s := range subs {
			if (hasOv && ov) || (!hasOv && subShown(s, approvals)) || inp.Peek[s.ID] {
				shownSubs[s.ID] = true
			}
		}
		var shown []*client.Agent
		for _, k := range kids {
			if k.Role != client.RoleSubagent || shownSubs[k.ID] {
				shown = append(shown, k)
			}
		}
		sorted := arrange(shown, keyedA, inp.Sort, inp.Order, nil, desired, false)
		// Workers before sub-agents, each in the sort order.
		sort.SliceStable(sorted, func(i, j int) bool {
			return sorted[i].Role != client.RoleSubagent && sorted[j].Role == client.RoleSubagent
		})
		for _, k := range sorted {
			node.kids = append(node.kids, build(k, false, depth+1))
		}
		for _, k := range subs {
			seen[k.ID] = true // folded ones too: not roots
		}
		if hidden := len(subs) - len(shownSubs); hidden > 0 {
			c := Size[KindChip]
			done := true // "+N finished" when every one folded is over
			for _, s := range subs {
				if !shownSubs[s.ID] && !s.Ended && !finished(s.Status) {
					done = false
				}
			}
			node.kids = append(node.kids, &tnode{n: &Node{ID: "chip:" + a.ID, Kind: KindChip, W: c[0], H: c[1], Group: rk, Parent: a.ID, Hidden: hidden, Finished: done}, depth: depth + 1})
		}
		return node
	}
	var trees []*tnode
	for _, r := range roots {
		trees = append(trees, build(r, true, 0))
	}
	for _, a := range list {
		if !seen[a.ID] {
			trees = append(trees, build(a, true, 0)) // cycles
		}
	}
	if len(folded) > 0 {
		var first *client.Agent
		for _, a := range rounds {
			if !foldedIDs[a.ID] {
				first = a
				break
			}
		}
		i := -1
		for j, t := range trees {
			if first != nil && t.n.ID == first.ID {
				i = j
				break
			}
		}
		if i >= 0 {
			var deepen func(x *tnode)
			deepen = func(x *tnode) {
				x.depth++
				for _, k := range x.kids {
					deepen(k)
				}
			}
			deepen(trees[i])
			c := Size[KindChip]
			trees[i] = &tnode{n: &Node{ID: "chip:rounds:" + tid, Kind: KindChip, W: c[0], H: c[1], Group: rk, Rounds: base, Hidden: len(folded)}, kids: []*tnode{trees[i]}}
		}
	}

	// Layered tidy tree: each depth is a column (rows, top down) as wide
	// as its widest node; along the other axis a subtree takes the room of
	// its children or of itself, whichever is more, and centres on them.
	mainOf := func(n *Node) float32 {
		if lr {
			return n.W
		}
		return n.H
	}
	crossOf := func(n *Node) float32 {
		if lr {
			return n.H
		}
		return n.W
	}
	gapOf := func(n *Node) float32 {
		if n.Kind == KindSub || n.Kind == KindChip {
			return sp.sub
		}
		return sp.cross
	}
	var depthSize []float32
	var walk func(x *tnode)
	walk = func(x *tnode) {
		for len(depthSize) <= x.depth {
			depthSize = append(depthSize, 0)
		}
		depthSize[x.depth] = max(depthSize[x.depth], mainOf(x.n))
		for _, k := range x.kids {
			walk(k)
		}
	}
	for _, t := range trees {
		walk(t)
	}
	if len(advisors) > 0 && len(depthSize) > 0 {
		s := Size[KindAdvisor]
		if lr {
			depthSize[0] = max(depthSize[0], s[0])
		} else {
			depthSize[0] = max(depthSize[0], s[1])
		}
	}
	depthPos := make([]float32, max(1, len(depthSize)))
	for d := 1; d < len(depthSize); d++ {
		depthPos[d] = depthPos[d-1] + depthSize[d-1] + sp.main
	}
	var measure func(x *tnode) float32
	measure = func(x *tnode) float32 {
		if len(x.kids) == 0 {
			x.ext = crossOf(x.n)
			return x.ext
		}
		var s float32
		for i, k := range x.kids {
			s += measure(k)
			if i > 0 {
				s += gapOf(k.n)
			}
		}
		x.ext = max(crossOf(x.n), s)
		return x.ext
	}
	var place func(x *tnode, start, dx, dy float32)
	place = func(x *tnode, start, dx, dy float32) {
		if x.n.Agent != nil {
			if off, ok := inp.Offsets[x.n.ID]; ok {
				dx += off.X
				dy += off.Y
			}
		}
		c := start + (x.ext-crossOf(x.n))/2
		m := depthPos[x.depth]
		if lr {
			x.n.X, x.n.Y = m+dx, c+dy+treeHead
		} else {
			x.n.X, x.n.Y = c+dx, m+dy+treeHead
		}
		B.nodes = append(B.nodes, x.n)
		if len(x.kids) == 0 {
			return
		}
		var kw float32
		for i, k := range x.kids {
			kw += k.ext
			if i > 0 {
				kw += gapOf(k.n)
			}
		}
		s := start + (x.ext-kw)/2
		for _, k := range x.kids {
			place(k, s, dx, dy)
			s += k.ext + gapOf(k.n)
		}
		p := x.n
		workers := 0
		for _, k := range x.kids {
			kind := "sub"
			if k.n.Kind == KindWorker || k.n.Kind == KindLead {
				kind = "dispatch"
			}
			if k.n.Kind == KindWorker {
				workers++
			}
			net := k.n.Agent != nil && devOf(p.Agent) != devOf(k.n.Agent)
			e := &Edge{ID: "e:" + k.n.ID, Kind: kind, From: p.ID, To: k.n.ID, Net: net}
			if lr {
				e.H, e.X1, e.Y1, e.X2, e.Y2 = true, p.X+p.W, p.Y+p.H/2, k.n.X, k.n.Y+k.n.H/2
			} else {
				e.X1, e.Y1, e.X2, e.Y2 = p.X+p.W/2, p.Y+p.H, k.n.X+k.n.W/2, k.n.Y
			}
			B.edges = append(B.edges, e)
		}
		if p.Kind == KindLead && workers > 0 {
			if lr {
				B.labels = append(B.labels, &Label{ID: "l:" + p.ID, X: p.X + p.W + 10, Y: p.Y + p.H/2 - 30, N: workers})
			} else {
				B.labels = append(B.labels, &Label{ID: "l:" + p.ID, X: p.X + p.W/2 + 12, Y: p.Y + p.H + 14, N: workers})
			}
		}
	}
	// The advisor beside its lead: at the lead's level, after it along the
	// other axis (the lead's level holds only the lead, so the room is
	// free within its tree; past it, the next tree moves on).
	beside := func(ld *Node, leadCross float32, a *client.Agent) float32 {
		s := Size[KindAdvisor]
		_, pinned := inp.Offsets[a.ID]
		n := &Node{ID: a.ID, Kind: KindAdvisor, W: s[0], H: s[1], Group: rk, Agent: a, Parent: ld.ID, Ghost: show[a.ID], Pinned: pinned}
		off := inp.Offsets[a.ID]
		var cross float32
		if lr {
			cross = leadCross + ld.H + sp.cross
			n.X, n.Y = ld.X+(ld.W-n.W)/2+off.X, ld.Y+ld.H+sp.cross+off.Y
		} else {
			cross = leadCross + ld.W + sp.cross
			n.X, n.Y = ld.X+ld.W+sp.cross+off.X, ld.Y+(ld.H-n.H)/2+off.Y
		}
		B.nodes = append(B.nodes, n)
		e := &Edge{ID: "e:" + a.ID, Kind: "advise", From: ld.ID, To: a.ID, Net: devOf(ld.Agent) != devOf(a)}
		if lr {
			e.X1, e.Y1, e.X2, e.Y2 = ld.X+ld.W/2, ld.Y+ld.H, n.X+n.W/2, n.Y
		} else {
			e.H, e.X1, e.Y1, e.X2, e.Y2 = true, ld.X+ld.W, ld.Y+ld.H/2, n.X, n.Y+n.H/2
		}
		B.edges = append(B.edges, e)
		return cross + crossOf(n)
	}
	var at float32
	for _, x := range trees {
		measure(x)
		start := at
		place(x, at, 0, 0)
		at += x.ext + sp.tree
		if x.n.ID == lead && len(advisors) > 0 {
			ld, cross := x.n, start+(x.ext-crossOf(x.n))/2
			for _, a := range advisors {
				end := beside(ld, cross, a)
				ld, cross = B.nodes[len(B.nodes)-1], end-crossOf(B.nodes[len(B.nodes)-1])
				at = max(at, end+sp.tree)
			}
			advisors = nil
		}
	}
	// A lead folded into a loop's chip: its advisor is a card of its own.
	for _, a := range advisors {
		s := Size[KindAdvisor]
		n := &Node{ID: a.ID, Kind: KindAdvisor, W: s[0], H: s[1], Group: rk, Agent: a, Ghost: show[a.ID]}
		if lr {
			n.X, n.Y = 0, at+treeHead
		} else {
			n.X, n.Y = at, treeHead
		}
		B.nodes = append(B.nodes, n)
		at += crossOf(n) + sp.tree
	}

	// The latest team message between two agents both on the graph: along
	// their edge when one is the other's parent, else as an arc.
	if len(inp.Messages) > 0 {
		nodeAt := make(map[string]*Node, len(B.nodes))
		for _, n := range B.nodes {
			nodeAt[n.ID] = n
		}
		for i := len(inp.Messages) - 1; i >= 0; i-- {
			m := inp.Messages[i]
			if m.TaskID != tid || m.From == m.To {
				continue
			}
			a, b := nodeAt[m.From], nodeAt[m.To]
			if a == nil || b == nil {
				continue
			}
			var down, up *Edge
			for _, e := range B.edges {
				if down == nil && e.From == m.From && e.To == m.To {
					down = e
				}
				if up == nil && e.From == m.To && e.To == m.From {
					up = e
				}
			}
			if e := down; e != nil || up != nil {
				if e == nil {
					e = up
					e.Flow = -1
				} else {
					e.Flow = 1
				}
				e.Time, e.Text = m.Time, m.Text
				break
			}
			var same bool
			if lr {
				same = abs32(a.X-b.X) < 40
			} else {
				same = abs32(a.Y-b.Y) < 40
			}
			net := devOf(a.Agent) != devOf(b.Agent)
			l := &Line{ID: "m:" + tk, From: m.From, To: m.To, Text: m.Text, Time: m.Time, Net: net}
			switch {
			case same && lr:
				u, d := a, b
				if a.Y > b.Y {
					u, d = b, a
				}
				l.X1, l.Y1, l.X2, l.Y2, l.Side = u.X+u.W, u.Y+u.H/2, d.X+d.W, d.Y+d.H/2, "right"
			case same:
				le, ri := a, b
				if a.X > b.X {
					le, ri = b, a
				}
				l.X1, l.Y1, l.X2, l.Y2, l.Side = le.X+le.W/2, le.Y, ri.X+ri.W/2, ri.Y, "up"
			default:
				l.X1, l.Y1, l.X2, l.Y2, l.Side = a.X+a.W/2, a.Y+a.H/2, b.X+b.W/2, b.Y+b.H/2, "none"
			}
			B.lines = append(B.lines, l)
			break
		}
	}
	bbox(B)
	// The head's room is over the topmost card wherever it is: a card
	// put above its own place (a new draft, where the person clicked; a
	// drag) took the tree's top with it, and the head sat on the card.
	if solo {
		B.minY = min(B.minY, treeHead) // no head: the card is the top
	} else {
		B.minY = min(B.minY-treeHead, 0)
	}
	if lr && !solo {
		B.maxX += 64 // room for the message arcs on the right
	}
	tree.X, tree.Y, tree.W, tree.H = B.minX, B.minY, B.maxX-B.minX, B.maxY-B.minY
	return B
}

// subShown is the default for a sub-agent nobody folded or opened by
// hand: one that still works shows, one that is over folds into its
// parent's chip, however it ended (done, stopped or failed). A background
// task shows while it runs and the moment after.
func subShown(s *client.Agent, approvals map[string]int) bool {
	if s.BgTask != "" {
		return true
	}
	if s.Ended || s.Shown() == client.StatusError {
		return false
	}
	return !finished(s.Status) || Lively(s, approvals)
}
