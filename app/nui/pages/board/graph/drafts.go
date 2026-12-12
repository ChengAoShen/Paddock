package graph

// Draft agents on the Graph (client.TeamAPI; the owner's sketch in
// release/research/GRAPH-ORCHESTRATION-SKETCH.md): a right click on the
// background adds one where it was clicked ("Add Agent here": under the
// lead of the tree there, else a new tree in the project there); a draft
// is a dashed card, as a planned teammate is, kept by the Hub so every
// device shows it, running nothing until it is launched. Selecting it
// opens its editor in the side panel (or the floating card): name,
// program, model, mode, effort and machine (the start page's row),
// folder, duty, what it may do, first task, role and when it sleeps. Its
// menu launches it, sets its role, adds an advisor for it or deletes it;
// a tree with drafts has "Launch" in its head. A phone only shows them.

import (
	"context"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/newtask"
)

// draftSave is how long an edit rests before it is saved.
const draftSave = nui.FormSyncDelay

// draftEd is the draft being edited: its fields as the person has them
// (Local) and as the Hub last confirmed them (Base), kept by the form
// rule every saving form goes by (nui.FormSync), and the start page's
// member row (m).
type draftEd struct {
	nui.FormSync[client.Draft]
	m client.Member
}

// id is the draft being edited ("" when none is).
func (e *draftEd) id() string { return e.Key() }

func draftMember(d client.Draft) client.Member {
	return client.Member{Program: d.Program, Model: d.Model, Mode: d.Mode, Effort: d.Effort, Device: d.Device}
}

// placeT is where a new draft goes, in world units, once it is laid out.
type placeT struct {
	id   string
	x, y float32
}

// roleAsk is "Change its role?" before a running agent's role changes.
type roleAsk struct {
	open     bool
	id, role string
}

// canDraft says whether drafts can be made and changed here: a source
// with drafts, full permission, not a phone.
func (g *gview) canDraft() bool {
	if !g.canFull || g.p.Phone {
		return false
	}
	_, ok := g.p.App.Backend().Source().(client.TeamAPI)
	return ok
}

func (g *gview) draftDo(fn func(ctx context.Context, ops client.TeamAPI) error, then func()) {
	g.p.App.Do(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.TeamAPI)
		if !ok {
			return errUnsupported
		}
		return fn(ctx, ops)
	}, then)
}

// leadOfTask is the lead of a task's tree: its lead agent, or the top
// draft of a tree of drafts.
func (g *gview) leadOfTask(taskID string) *client.Agent {
	if client.IsDraftTask(taskID) {
		return g.findAgent(strings.TrimPrefix(taskID, "draft:"))
	}
	if t := findTask(g.w, taskID); t != nil && t.Lead != "" {
		return g.findAgent(t.Lead)
	}
	return nil
}

// findAgent is an agent of the workspace or a draft.
func (g *gview) findAgent(id string) *client.Agent {
	if a := agentByID(g.w, id); a != nil {
		return a
	}
	for i := range g.drafts {
		if g.drafts[i].ID == id {
			return &g.drafts[i]
		}
	}
	return nil
}

// projectPath is the folder of a project the Graph shows.
func (g *gview) projectPath(id string) string {
	for _, p := range g.w.Projects {
		if p.ID == id {
			return p.Path
		}
	}
	for _, p := range client.DraftProjects(g.w) {
		if p.ID == id {
			return p.Path
		}
	}
	return ""
}

// placeNew moves a new draft to where it was asked for, once laid out.
func (g *gview) placeNew() {
	s := g.s
	pa := s.placeAt
	if pa == nil || s.L == nil {
		return
	}
	n := s.L.ByID[pa.id]
	if n == nil {
		return
	}
	s.placeAt = nil
	x, y := nearestDraftSpot(s.L, n, pa.x-n.W/2, pa.y-n.H/2)
	dx, dy := x-n.X, y-n.Y
	if dx*dx+dy*dy < 24*24 {
		auto := Rect{n.X, n.Y, n.W, n.H}
		overlap := false
		for _, card := range s.L.Nodes {
			if card != n && hit(auto, card.X, card.Y, card.W, card.H) {
				overlap = true
				break
			}
		}
		if !overlap {
			return
		}
	}
	SetPrefs(g.p.App, func(p *Prefs) {
		pos := p.Pos[p.GroupBy]
		if pos == nil {
			pos = map[string]Offset{}
		}
		cur := pos[pa.id]
		pos[pa.id] = Offset{cur.X + dx, cur.Y + dy}
		p.Pos[p.GroupBy] = pos
	})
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

// editing is the editor's state for draft d: a new one for another draft;
// the Hub's when it changed there, nothing waits to be saved here, no
// save runs and no field has the keyboard (nui.FormSync).
func (g *gview) editing(d client.Draft) *draftEd {
	e := &g.s.ed
	e.Same = sameDraft
	e.Begin(d.ID, d, g.now)
	if m := draftMember(e.Local); m != draftMember(memberDraft(e.m)) {
		e.m = m // the Hub's value came in
	}
	return e
}

func memberDraft(m client.Member) client.Draft {
	return client.Draft{Program: m.Program, Model: m.Model, Mode: m.Mode, Effort: m.Effort, Device: m.Device}
}

// putEdit is the editor's save: the draft goes to the Hub, and the form
// hears how it went once the workspace was read again.
func (g *gview) putEdit() func(d client.Draft, done func(error)) {
	return nui.SaveForm(g.p.App, func(ctx context.Context, src client.Source, d client.Draft) error {
		ops, ok := src.(client.TeamAPI)
		if !ok {
			return errUnsupported
		}
		_, err := ops.PutDraft(ctx, d)
		return err
	})
}

// sameDraft compares what the person sets of two drafts.
func sameDraft(a, b client.Draft) bool {
	a.Created, a.Updated, a.Repo, a.Team = b.Created, b.Updated, b.Repo, b.Team
	return a == b
}

// saveDraft saves the edit now, when it changed.
func (g *gview) saveDraft() {
	g.s.ed.Flush(g.putEdit())
}

// launchDrafts starts drafts (and those they are under), the edit saved
// first.
func (g *gview) launchDrafts(ids []string) {
	s := g.s
	var pending *client.Draft
	if e := &s.ed; e.Dirty() {
		cp := e.Local
		pending = &cp
	}
	g.draftDo(func(ctx context.Context, ops client.TeamAPI) error {
		if pending != nil {
			if _, err := ops.PutDraft(ctx, *pending); err != nil {
				return err
			}
		}
		return ops.LaunchDrafts(ctx, ids)
	}, func() {
		for _, id := range ids {
			if s.selected == id {
				s.selected = ""
			}
		}
		s.ed = draftEd{}
	})
}

func (g *gview) deleteDraft(id string) {
	s := g.s
	g.undoDelete(id) // ⌘Z makes it again (undo.go)
	g.draftDo(func(ctx context.Context, ops client.TeamAPI) error { return ops.DeleteDraft(ctx, id) }, func() {
		if s.selected == id {
			s.selected = ""
		}
		if s.ed.id() == id {
			s.ed = draftEd{}
		}
	})
}

// setDraftRole changes a draft's role: a lead leaves what it was under
// (a tree of its own, in that one's folder), a member, reviewer or
// advisor stays under it.
func (g *gview) setDraftRole(id, role string) {
	d := client.DraftOf(g.w, client.Agent{ID: id, Draft: true})
	if d == nil {
		return
	}
	g.undoDraftChange(nui.T("Role"), id)
	n := *d
	if g.s.ed.id() == id {
		n = g.s.ed.Local
	}
	switch role {
	case client.DraftLead:
		if n.Parent != "" {
			if p := g.findAgent(n.Parent); p != nil && n.Dir == "" {
				n.Dir = p.Dir
				if pd := client.DraftOf(g.w, *p); pd != nil {
					n.Dir = nonEmptyStr(pd.Repo, pd.Dir)
				}
			}
		}
		n.Parent, n.Role = "", ""
	case client.DraftWorker:
		n.Role = ""
	default:
		n.Role = role
	}
	if g.s.ed.id() == id {
		g.s.ed.Local = n
		g.saveDraft()
		return
	}
	g.draftDo(func(ctx context.Context, ops client.TeamAPI) error {
		_, err := ops.PutDraft(ctx, n)
		return err
	}, nil)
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
	s := g.s
	d := client.Draft{Parent: a.ID, Role: client.DraftAdvisor, Program: a.Program, Mode: "plan", ReadOnly: true,
		Duty: nui.T("Reads its work and advises; changes nothing.")}
	for _, pr := range g.w.Programs {
		if pr.ID == "claude" && pr.Installed {
			d.Program = "claude"
		}
	}
	var made client.Draft
	g.draftDo(func(ctx context.Context, ops client.TeamAPI) error {
		var err error
		made, err = ops.PutDraft(ctx, d)
		return err
	}, func() {
		s.selected, s.ed, s.newDraft = made.ID, draftEd{}, made.ID
		id := made.ID
		g.pushUndo(nui.T("Add"), func(g *gview) { g.deleteDrafts([]string{id}) })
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
func (g *gview) draftMenu(m *ui.Menu, a *client.Agent) {
	g.s.menuLive = true
	d := client.DraftOf(g.w, *a)
	if d == nil {
		return
	}
	id := a.ID
	if m.Item(nui.T("Edit")).Chosen() {
		g.s.selected = id
	}
	if m.Item(nui.T("Launch")).Chosen() {
		g.launchDrafts([]string{id})
	}
	m.Separator()
	role := draftRoleOf(d)
	for _, r := range []struct{ role, label string }{
		{client.DraftLead, "Set as lead"}, {client.DraftWorker, "Set as member"}, {client.DraftReviewer, "Set as reviewer"},
	} {
		it := m.Item(nui.T(r.label)).Checked(role == r.role).Disabled(r.role != client.DraftLead && d.Parent == "")
		if it.Chosen() && role != r.role {
			g.setDraftRole(id, r.role)
		}
	}
	if m.Item(nui.T("Add an advisor for it…")).Disabled(role == client.DraftAdvisor).Chosen() {
		g.addAdvisorDraft(a)
	}
	if g.canSaveTemplate(a) && m.Item(nui.T("Save as template…")).Chosen() {
		g.askSaveTemplate(a)
	}
	m.Separator()
	if m.Item(nui.T("Delete draft")).Danger().Chosen() {
		g.deleteDraft(id)
	}
}

// roleItems are a running agent's "Set as lead / member / reviewer" and
// "Add an advisor for it…": each asks first.
func (g *gview) roleItems(m *ui.Menu, a *client.Agent) {
	if !g.canFull || a.Role == client.RoleSubagent || IsAdvisor(a) || a.Planned {
		return
	}
	reviewer := g.reviews(a.ID) != ""
	cur := client.DraftWorker
	switch {
	case reviewer:
		cur = client.DraftReviewer
	case a.ParentID == "" || a.Role == client.RoleLead:
		cur = client.DraftLead
	}
	_, attach := g.p.App.Backend().Source().(client.TeamAPI)
	_, review := g.p.App.Backend().Source().(client.TeamAPI)
	m.Separator()
	for _, r := range []struct {
		role, label string
		ok          bool
	}{
		{client.DraftLead, "Set as lead", attach && client.CanDetach(g.w, a.ID)},
		{client.DraftWorker, "Set as member", attach && cur == client.DraftLead || review && reviewer},
		{client.DraftReviewer, "Set as reviewer", review && a.ParentID != "" && !reviewer},
	} {
		if m.Item(nui.T(r.label)).Checked(cur == r.role).Disabled(!r.ok && cur != r.role).Chosen() && cur != r.role {
			g.s.role = roleAsk{open: true, id: a.ID, role: r.role}
		}
	}
	if g.canDraft() && m.Item(nui.T("Add an advisor for it…")).Chosen() {
		g.addAdvisorDraft(a)
	}
}

// reviews is the agent a reviews by a rule (its session), or "".
func (g *gview) reviews(id string) string {
	for _, t := range g.w.Tasks {
		for _, r := range t.Reviews {
			if r.By == id && r.Of != "" {
				return r.Of
			}
		}
	}
	return ""
}

// roleDialog asks before a running agent's role changes, and changes it.
func (g *gview) roleDialog() {
	c, s := g.c, g.s
	d := &s.role
	if !d.open {
		return
	}
	a := agentByID(g.w, d.id)
	if a == nil {
		*d = roleAsk{}
		return
	}
	name := nui.RoleName(*a)
	var title, what string
	switch {
	case d.role == client.DraftLead:
		title, what = nui.T("Make {0} a lead?", name), nui.T("It leaves its team with the agents under it and leads them as a team of its own. Both agents are told.")
	case d.role == client.DraftReviewer:
		pn := ""
		if p := agentByID(g.w, a.ParentID); p != nil {
			pn = nui.RoleName(*p)
		}
		title, what = nui.T("Make {0} a reviewer?", name), nui.T("When {0} reports done, {1} reviews its changes first.", pn, name)
	case g.reviews(a.ID) != "":
		title, what = nui.T("Make {0} a member?", name), nui.T("It no longer reviews before the work is reported done.")
	default:
		title, what = nui.T("Make {0} a member?", name), nui.T("Choose the agent it works under next.")
	}
	nui.Modal(c, &d.open, title, 440, func() {
		ui.Text(c, what).FontSize(nui.FSSm).TextColor(g.k.Text)
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			*d = roleAsk{}
		}
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Change"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
			g.applyRole(*a, d.role)
			*d = roleAsk{}
		}
	})
	if !d.open {
		*d = roleAsk{}
	}
}

func (g *gview) applyRole(a client.Agent, role string) {
	switch {
	case role == client.DraftLead:
		g.detach(a.ID)
	case role == client.DraftReviewer:
		parent, by := a.ParentID, a.ID
		g.pushUndo(nui.T("Role"), func(g *gview) {
			g.p.App.Do(func(ctx context.Context, src client.Source) error {
				ops, ok := src.(client.TeamAPI)
				if !ok {
					return errUnsupported
				}
				return ops.DropReviewRule(ctx, parent)
			}, nil)
		})
		g.p.App.Do(func(ctx context.Context, src client.Source) error {
			ops, ok := src.(client.TeamAPI)
			if !ok {
				return errUnsupported
			}
			return ops.SetReviewRule(ctx, parent, client.ReviewRuleInput{By: client.ReviewBy{Session: by}, Rounds: client.DefaultReviewRounds})
		}, nil)
	case g.reviews(a.ID) != "":
		of, by := g.reviews(a.ID), a.ID
		g.pushUndo(nui.T("Role"), func(g *gview) {
			g.p.App.Do(func(ctx context.Context, src client.Source) error {
				ops, ok := src.(client.TeamAPI)
				if !ok {
					return errUnsupported
				}
				return ops.SetReviewRule(ctx, of, client.ReviewRuleInput{By: client.ReviewBy{Session: by}, Rounds: client.DefaultReviewRounds})
			}, nil)
		})
		g.p.App.Do(func(ctx context.Context, src client.Source) error {
			ops, ok := src.(client.TeamAPI)
			if !ok {
				return errUnsupported
			}
			return ops.DropReviewRule(ctx, of)
		}, nil)
	default:
		g.moveUnder(a.ID)
	}
}

// treeDrafts are the drafts of a tree, for its head's "Launch".
func (g *gview) treeDrafts(gr *Group) []string {
	if gr.TaskID == "" || !g.canDraft() {
		return nil
	}
	return client.DraftsOfTask(g.w, gr.TaskID)
}

// ── The editor ──

// draftBody is a draft's editor (the side panel, or the floating card).
func (g *gview) draftBody(a *client.Agent) {
	c, k, p, w := g.c, g.k, g.p, g.w
	d := client.DraftOf(w, *a)
	if d == nil {
		return
	}
	edit := g.canDraft()
	e := g.editing(*d)
	field := func(label string, body func()) {
		ui.Column(c).Gap(6).Children(func() {
			nui.SectLabel(c, label)
			body()
		})
	}
	ui.Row(c).Gap(6).Wrap().Children(func() {
		pill(c, nui.T("Draft"), nui.ToneGray, nui.FSXs)
		nui.Faint(c, nui.T("Runs nothing and uses no quota until it is launched."))
	})
	if !edit {
		if d.Duty != "" {
			ui.Text(c, d.Duty).FontSize(nui.FSSm).TextColor(k.Text).MaxLines(4)
		}
		return
	}
	field(nui.T("Name"), func() {
		in := e.Watch(nui.TextBox(c.Key("dn"), &e.Local.Name, a.ProgramName))
		if in.Changed() && len([]rune(e.Local.Name)) > 32 {
			e.Local.Name = string([]rune(e.Local.Name)[:32])
		}
	})
	field(nui.T("Agent program"), func() {
		newtask.MemberRow(c, p, w, &e.m)
		e.Local.Program, e.Local.Model, e.Local.Mode, e.Local.Effort, e.Local.Device = e.m.Program, e.m.Model, e.m.Mode, e.m.Effort, e.m.Device
	})
	if parent := g.findAgent(d.Parent); parent != nil {
		field(nui.T("Works under"), func() {
			ui.Row(c).Gap(8).Padding(0, 12).MinHeight(32).Radius(nui.RBtn).Background(k.Well).AlignItems(ui.Center).Children(func() {
				nui.Logo(c, parent.Icon, parent.ProgramName, 14)
				ui.Text(c, nui.RoleName(*parent)).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().MinWidth(0).Shrink(1)
			})
			nui.Faint(c, nui.T("It works in its own worktree of that agent's project."))
		})
	} else {
		field(nui.T("Project or folder"), func() {
			var opts []nui.Option
			for _, pr := range append(append([]client.Project(nil), w.Projects...), client.DraftProjects(w)...) {
				if pr.Path != "" {
					opts = append(opts, nui.Option{Value: pr.Path, Label: pr.Name, Hint: pr.Path})
				}
			}
			if len(opts) > 0 {
				nui.Dropdown(c.Key("dproj"), &e.Local.Dir, opts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Choose a project")})
			}
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				e.Watch(nui.TextBox(c.Key("ddir"), &e.Local.Dir, nui.T("Folder path"))).Grow(1).MinWidth(0)
				id, st := d.ID, g.s
				st.fp.Buttons(c, p, w, e.Local.Device, e.Local.Dir, func(dir string) {
					if st.ed.id() == id {
						st.ed.Local.Dir = dir
					}
				})
			})
		})
	}
	field(nui.T("Duty"), func() {
		e.Watch(nui.TextAreaBox(c.Key("dduty"), &e.Local.Duty, nui.T("What it is there for, in a sentence or two")).Lines(2, 5).FontSize(nui.FSSm))
	})
	if d.Role != client.DraftAdvisor {
		field(nui.T("What it may do"), func() {
			sw := func(label string, on *bool) {
				ui.Row(c.Key("sw:" + label)).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0)
					nui.Toggle(c, on).Label(label)
				})
			}
			sw(nui.T("May start teammates"), &e.Local.MayDelegate)
			sw(nui.T("May merge branches"), &e.Local.MayMerge)
			sw(nui.T("Read only"), &e.Local.ReadOnly)
		})
	}
	field(nui.T("First task (optional)"), func() {
		e.Watch(nui.TextAreaBox(c.Key("dtask"), &e.Local.Task, nui.T("Empty: it waits for your first message")).Lines(2, 8).FontSize(nui.FSSm))
	})
	if d.Parent != "" {
		field(nui.T("Role"), func() {
			role := draftRoleOf(&e.Local)
			opts := []nui.Option{{Value: client.DraftWorker, Label: nui.T("Member")}, {Value: client.DraftReviewer, Label: nui.T("Reviewer")},
				{Value: client.DraftAdvisor, Label: nui.T("Advisor")}}
			if nui.Dropdown(c.Key("drole"), &role, opts, nui.DropdownOpts{Field: true}).Changed() {
				if role == client.DraftWorker {
					role = ""
				}
				e.Local.Role = role
			}
		})
	}
	field(nui.T("When it is done"), func() {
		rc := nonEmptyStr(e.Local.Reclaim, client.ReclaimIdle)
		opts := []nui.Option{{Value: client.ReclaimIdle, Label: nui.T("Sleep when idle")}, {Value: client.ReclaimDone, Label: nui.T("Sleep when done")},
			{Value: client.ReclaimKeep, Label: nui.T("Keep running")}}
		if nui.Dropdown(c.Key("drec"), &rc, opts, nui.DropdownOpts{Field: true}).Changed() {
			e.Local.Reclaim = rc
			if rc == client.ReclaimIdle {
				e.Local.Reclaim = ""
			}
		}
	})
	ui.Row(c).Gap(8).Wrap().MarginTop(2).Children(func() {
		if nui.Btn(c, nui.T("Launch"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
			g.launchDrafts([]string{a.ID})
		}
		if nui.Btn(c, nui.T("Delete draft"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			g.deleteDraft(a.ID)
		}
		if n := g.s.L.ByID[a.ID]; n != nil {
			more := nui.Btn(c, nui.T("More"), "more", nui.BtnDefault, nui.BtnSm)
			more.PopoverMenuButton(func(m *ui.Menu) { g.draftMenu(m, a) }, nui.MenuLook(c, ui.PopoverMenuButtonOptions{}))
		}
	})
	// Saved once the edit rests: each change starts the wait again, and
	// it does not run down while an input method composes.
	e.End(c, g.now, g.putEdit())
}

// editingDraft says whether a draft's editor is open.
func (g *gview) editingDraft() bool {
	a := g.findAgent(g.s.selected)
	return a != nil && a.Draft && g.canDraft()
}

// leaveDraft saves the edit of a draft no longer selected.
func (g *gview) leaveDraft() {
	if e := &g.s.ed; e.id() != "" && e.id() != g.s.selected {
		g.saveDraft()
		*e = draftEd{}
	}
}

// draftMayGoUnder says whether draft id may go under agent or draft p:
// not itself, nor a draft under it, nor a sub-agent, an advisor or its
// parent already.
func (g *gview) draftMayGoUnder(id string, p *client.Agent) bool {
	if p.ID == id || p.Role == client.RoleSubagent || IsAdvisor(p) || p.Planned || nui.IsHistory(*p) {
		return false
	}
	d := client.DraftOf(g.w, client.Agent{ID: id, Draft: true})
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
	d := client.DraftOf(g.w, client.Agent{ID: id, Draft: true})
	if d == nil {
		return
	}
	n := *d
	if g.s.ed.id() == id {
		n = g.s.ed.Local
	}
	n.Parent, n.Team = parent, ""
	if g.s.ed.id() == id {
		g.s.ed.Local = n
		g.saveDraft()
		return
	}
	g.draftDo(func(ctx context.Context, ops client.TeamAPI) error {
		_, err := ops.PutDraft(ctx, n)
		return err
	}, nil)
}

// emptyAt says whether a point of the view (its units) is on the bare
// background: no card, no floating card under it.
func (g *gview) emptyAt(x, y float32) bool {
	s := g.s
	if s.L == nil {
		return false
	}
	if p := s.popB; p.W > 0 {
		wx, wy := s.rootB.X+x, s.rootB.Y+y
		if wx >= p.X && wx <= p.X+p.W && wy >= p.Y && wy <= p.Y+p.H {
			return false
		}
	}
	wx, wy := (x-s.v.tx)/s.v.k, (y-s.v.ty)/s.v.k
	for _, n := range s.L.Nodes {
		if wx >= n.X && wx <= n.X+n.W && wy >= n.Y && wy <= n.Y+n.H {
			return false
		}
	}
	return true
}
