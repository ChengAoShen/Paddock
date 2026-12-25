package graph

// Draft agents on the Graph (client.TeamAPI; the owner's sketch in
// release/research/GRAPH-ORCHESTRATION-SKETCH.md): a right click on the
// background adds one where it was clicked ("Add Agent here": under the
// lead of the tree there, else a new tree in the project there); a draft
// is a dashed card, as a planned teammate is, kept by the Hub so every
// device shows it, running nothing until it is launched. Selecting it
// opens its editor in the side panel (or the floating card): name,
// program, model, mode, effort and machine (one member row),
// folder, duty, what it may do, first task, role and when it sleeps. Its
// menu launches it, sets its role, adds an advisor for it or deletes it;
// a tree with drafts has "Launch" in its head. A phone only shows them.

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// placeT is where a new draft goes, in world units, once it is laid out.
type placeT struct {
	id   string
	x, y float32
}

// canDraft says whether drafts can be made and changed here: a source
// with drafts, full permission, not a phone.
func (g *gview) canDraft() bool { return !g.p.Phone && g.full() && g.hasTeam() }

// leadOfTask is the lead of a task's tree: its lead agent, or the top
// draft of a tree of drafts.
func (g *gview) leadOfTask(taskID string) *client.Agent {
	if client.IsDraftTask(taskID) {
		return g.findAgent(strings.TrimPrefix(taskID, "draft:"))
	}
	if t := findTask(g.w(), taskID); t != nil && t.Lead != "" {
		return g.findAgent(t.Lead)
	}
	return nil
}

// findAgent is an agent of the workspace or a draft.
func (g *gview) findAgent(id string) *client.Agent {
	if id == "" {
		return nil
	}
	if a := agentByID(g.w(), id); a != nil {
		return a
	}
	return agentByID(&client.Workspace{Agents: g.f().drafts}, id)
}

// draftOf is the draft of id, or nil.
func (g *gview) draftOf(id string) *client.Draft {
	return client.DraftOf(g.w(), client.Agent{ID: id, Draft: true})
}

// projectPath is the folder of a project the Graph shows.
func (g *gview) projectPath(id string) string {
	for _, p := range slices.Concat(g.w().Projects, client.DraftProjects(g.w())) {
		if p.ID == id {
			return p.Path
		}
	}
	return ""
}

// placeNew moves a new draft to where it was asked for, once laid out.
func (g *gview) placeNew() {
	s, L := g.s, g.s.lay.Peek()
	pa := s.placeAt
	if pa == nil {
		return
	}
	n := L.ByID[pa.id]
	if n == nil {
		return
	}
	s.placeAt = nil
	x, y := nearestDraftSpot(L, n, pa.x-n.W/2, pa.y-n.H/2)
	dx, dy := x-n.X, y-n.Y
	if dx*dx+dy*dy < 24*24 && !slices.ContainsFunc(L.Nodes, func(o *Node) bool { return o != n && hit(Rect{n.X, n.Y, n.W, n.H}, o.X, o.Y, o.W, o.H) }) {
		return // near enough where the layout has it
	}
	g.offset(pa.id, dx, dy)
}

// nearestDraftSpot finds the nearest free top-left position. Each card
// excludes a rectangle of possible draft origins. The closest point outside
// their union is on a projection onto an edge or at an intersection of edges.
func nearestDraftSpot(l *Layout, draft *Node, x, y float32) (float32, float32) {
	type obstacle struct{ left, top, right, bottom float32 }
	const gap = 4
	blocked := make([]obstacle, 0, len(l.Nodes))
	onCard := false
	for _, n := range l.Nodes {
		if n == draft {
			continue
		}
		b := obstacle{n.X - draft.W - gap, n.Y - draft.H - gap, n.X + n.W + gap, n.Y + n.H + gap}
		blocked = append(blocked, b)
		onCard = onCard || (x > b.left && x < b.right && y > b.top && y < b.bottom)
	}
	if !onCard {
		return x, y
	}

	sort.Slice(blocked, func(i, j int) bool { return blocked[i].top < blocked[j].top })
	// At a candidate x, merge overlapping vertical intervals to find
	// the nearest y outside the blocked interval containing the request.
	freeY := func(cx float32) float32 {
		var top, bottom float32
		haveInterval := false
		for _, b := range blocked {
			if b.top >= y && (!haveInterval || bottom <= y) {
				break
			}
			if cx <= b.left || cx >= b.right {
				continue
			}
			if haveInterval && b.top >= bottom && y < bottom {
				break
			}
			if !haveInterval || b.top >= bottom {
				top, bottom, haveInterval = b.top, b.bottom, true
			} else {
				bottom = max(bottom, b.bottom)
			}
		}
		if haveInterval && y > top && y < bottom {
			if y-top < bottom-y {
				return top
			}
			return bottom
		}
		return y
	}
	bestX, bestY := x, freeY(x)
	dist := (bestY - y) * (bestY - y)
	for _, b := range blocked {
		for _, cx := range []float32{b.left, b.right} {
			dx := cx - x
			if dx*dx >= dist {
				continue
			}
			cy := freeY(cx)
			dy := cy - y
			if d := dx*dx + dy*dy; d < dist {
				bestX, bestY, dist = cx, cy, d
			}
		}
	}
	return bestX, bestY
}

// leave has the drafts' editor save no more: they are launched or deleted;
// stay takes that back (it failed), letGo lets the selection go (it is
// done).
func (g *gview) leave(ids []string) {
	for _, id := range ids {
		g.s.leaving[id] = true
	}
}

func (g *gview) stay(ids []string) {
	for _, id := range ids {
		delete(g.s.leaving, id)
	}
}

func (g *gview) letGo(ids []string) {
	if slices.Contains(ids, g.s.selected.Peek()) {
		g.s.selected.Set("")
	}
}

// edited is the draft of id as its editor has it, else d.
func (g *gview) edited(id string, d client.Draft) client.Draft {
	if g.s.form != nil && g.s.formOf == id {
		return ui.Untrack(g.s.form.Get)
	}
	return d
}

// launchDrafts starts drafts (and those they are under), the edit saved
// first. A launch under way is not asked for again (a second click while
// the program starts made a second agent; the Hub refuses it too).
func (g *gview) launchDrafts(ids []string) {
	s := g.s
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return s.launching[id] })
	if len(ids) == 0 {
		return
	}
	var pending *client.Draft
	if s.form != nil && s.form.Dirty() {
		d := ui.Untrack(s.form.Get)
		pending = &d
	}
	for _, id := range ids {
		s.launching[id] = true
	}
	g.leave(ids)
	g.p.App.DoErr(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		if pending != nil {
			if _, err := ops.PutDraft(ctx, *pending); err != nil {
				return err
			}
		}
		return ops.LaunchDrafts(ctx, ids)
	}, func(err error) {
		for _, id := range ids {
			delete(s.launching, id)
		}
		if err != nil {
			g.stay(ids)
			return
		}
		g.letGo(ids)
	})
}

func (g *gview) deleteDraft(id string) {
	g.undoDelete(id) // ⌘Z makes it again (undo.go)
	g.deleteDrafts([]string{id})
}

// putDraft saves draft d, in its editor when that is open.
func (g *gview) putDraft(d client.Draft) {
	if g.s.form != nil && g.s.formOf == d.ID {
		g.s.form.Edit(func(v *client.Draft) { *v = d })
		g.s.form.Flush()
		return
	}
	g.team(func(ctx context.Context, ops client.TeamAPI) error {
		_, err := ops.PutDraft(ctx, d)
		return err
	}, nil)
}

// setDraftRole changes a draft's role: a lead leaves what it was under
// (a tree of its own, in that one's folder), a member, reviewer or
// advisor stays under it.
func (g *gview) setDraftRole(id, role string) {
	d := g.draftOf(id)
	if d == nil {
		return
	}
	g.undoDraftChange(nui.T("Role"), id)
	n := g.edited(id, *d)
	switch role {
	case client.DraftLead:
		if p := g.findAgent(n.Parent); p != nil && n.Dir == "" {
			n.Dir = p.Dir
			if pd := client.DraftOf(g.w(), *p); pd != nil {
				n.Dir = nonEmptyStr(pd.Repo, pd.Dir)
			}
		}
		n.Parent, n.Role = "", ""
	case client.DraftWorker:
		n.Role = ""
	default:
		n.Role = role
	}
	g.putDraft(n)
}

func nonEmptyStr(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// addAdvisorDraft adds an advisor draft for an agent or draft, and opens
// it.
func (g *gview) addAdvisorDraft(a *client.Agent) {
	d := advisorDraft()
	d.Parent, d.Program = a.ID, g.advisorProgram(a.Program)
	var made client.Draft
	g.team(func(ctx context.Context, ops client.TeamAPI) (err error) {
		made, err = ops.PutDraft(ctx, d)
		return err
	}, func() {
		g.selectNew(made.ID)
		g.pushUndo(nui.T("Add"), func(g *gview) { g.deleteDrafts([]string{made.ID}) })
	})
}

// draftRoleOf is a draft's role as its menu checks it.
func draftRoleOf(d *client.Draft) string {
	switch {
	case d.Role == client.DraftAdvisor || d.Role == client.DraftReviewer:
		return d.Role
	case d.Parent == "":
		return client.DraftLead
	}
	return client.DraftWorker
}

// draftMenu is a draft's menu (right click and "⋯").
func (g *gview) draftMenu(m *nui.Menu, a *client.Agent) {
	d := client.DraftOf(g.w(), *a)
	if d == nil {
		return
	}
	id := a.ID
	m.Item(nui.T("Edit")).OnClick(func() { g.s.selected.Set(id) })
	m.Item(nui.T("Launch")).OnClick(func() { g.launchDrafts([]string{id}) })
	m.Separator()
	role := draftRoleOf(d)
	for _, r := range []struct{ role, label string }{
		{client.DraftLead, "Set as lead"}, {client.DraftWorker, "Set as member"}, {client.DraftReviewer, "Set as reviewer"},
	} {
		m.Item(nui.T(r.label)).Checked(role == r.role).Disabled(r.role != client.DraftLead && d.Parent == "").OnClick(func() {
			if role != r.role {
				g.setDraftRole(id, r.role)
			}
		})
	}
	m.Item(nui.T("Add an advisor…")).Disabled(role == client.DraftAdvisor).OnClick(func() { g.addAdvisorDraft(a) })
	if g.canSaveTemplate(a) {
		m.Item(nui.T("Save as template…")).OnClick(func() { g.askSaveTemplate(id) })
	}
	m.Separator()
	m.Item(nui.T("Delete draft")).Danger().OnClick(func() { g.deleteDraft(id) })
}

// draftMayGoUnder says whether draft id may go under agent or draft p:
// not itself, nor a draft under it, nor a sub-agent, an advisor or its
// parent already.
func (g *gview) draftMayGoUnder(id string, p *client.Agent) bool {
	if p.ID == id || p.Role == client.RoleSubagent || IsAdvisor(p) || p.Planned || nui.IsHistory(*p) {
		return false
	}
	d := g.draftOf(id)
	if d == nil || d.Parent == p.ID {
		return false
	}
	for cur, i := p, 0; cur != nil && cur.Draft && i < 64; i++ {
		if cur.ParentID == id {
			return false
		}
		cur = g.findAgent(cur.ParentID)
	}
	return true
}

// draftUnder puts a draft under an agent or another draft.
func (g *gview) draftUnder(id, parent string) {
	if d := g.draftOf(id); d != nil {
		n := g.edited(id, *d)
		n.Parent, n.Team = parent, ""
		g.putDraft(n)
	}
}

// emptyAt says whether a point of the canvas is on the bare background: no
// card under it.
func (g *gview) emptyAt(x, y float32) bool {
	wx, wy := g.worldAt(x, y)
	return !slices.ContainsFunc(g.s.lay.Peek().Nodes, func(n *Node) bool { return wx >= n.X && wx <= n.X+n.W && wy >= n.Y && wy <= n.Y+n.H })
}
