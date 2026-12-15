package graph

// Putting an agent under another (client.TeamAPI): a line dragged from a
// card's handle to another card, or "Move under…" in its menu (a picker,
// for phones, where drags are hard). The agents it may not go under (itself,
// what works under it, the lead it has) dim while the line is drawn; the
// one under the line's end lights up. A drop asks once ("Put X under
// Y?"); errors are toasts, as the page's other actions'.
//
// The handle shows on a card the pointer is over (on a touch screen, on
// the selected card); a long press on a card opens its menu, where "Move
// under…" is. "Detach from team" takes an agent from under its lead.

import (
	"context"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// linkState is a line being drawn from an agent's handle.
type linkState struct {
	from string  // the agent the line starts at
	x, y float32 // the line's end, in world units
	over string  // the agent under its end, when it may go under it
}

// attachDlg is the question after a drop, or the picker of "Move under…".
type attachDlg struct {
	open       bool
	id, parent string
	pick       bool // a picker: no parent chosen yet
}

// canLink says whether an agent's card offers the handle.
func (g *gview) canLink(n *Node, a *client.Agent) bool {
	if !g.canFull || n.Ghost || a.Role == client.RoleSubagent || n.Kind == KindSub || IsAdvisor(a) {
		return false
	}
	if a.Draft {
		return g.canDraft() // a draft goes under an agent or a draft (drafts.go)
	}
	_, ok := g.p.App.Backend().Source().(client.TeamAPI)
	return ok
}

// linkTargets are the agents the line's agent may go under, while a line
// is drawn.
func (g *gview) linkTargets() map[string]bool {
	s := g.s
	if s.link.from == "" {
		return nil
	}
	ok := map[string]bool{}
	if from := g.findAgent(s.link.from); from != nil && from.Draft {
		for _, n := range s.L.Nodes {
			if n.Agent != nil && g.draftMayGoUnder(s.link.from, n.Agent) {
				ok[n.Agent.ID] = true
			}
		}
		return ok
	}
	for _, n := range s.L.Nodes {
		if n.Agent != nil && !IsAdvisor(n.Agent) && client.CanAttach(g.w, s.link.from, n.Agent.ID) == nil {
			ok[n.Agent.ID] = true
		}
	}
	return ok
}

// targetAt is the agent card under a world point that the line's agent
// may go under.
func (g *gview) targetAt(x, y float32) string {
	for _, n := range g.s.L.Nodes {
		if n.Agent == nil || !g.linkOK[n.Agent.ID] {
			continue
		}
		if x >= n.X && x <= n.X+n.W && y >= n.Y && y <= n.Y+n.H {
			return n.Agent.ID
		}
	}
	return ""
}

// linkHandle is the round handle on a card's edge a line is dragged from.
func (g *gview) linkHandle(n *Node, a *client.Agent) {
	c, k, s := g.c, g.k, g.s
	// Inside the card's edge: the pointer stays over the card on its way.
	sz := handleSize(g.kq)
	h := kit.Fill(ui.ButtonBase(c.Key("link:"+a.ID)).Absolute().Right(sz/4).Top((n.H-sz)/2).Size(sz, sz), k.SegOn, sz/2).Center().ZIndex(4).Border(max(1, 1.5/g.kq), k.Accent).TextColor(k.Accent).
		Label(nui.T("Put under another agent")).Tooltip(nui.T("Drag onto another agent to put it under that one"))
	if h.Hovered() || s.link.from == a.ID {
		h.Background(k.Accent).TextColor(k.AccentInk).Shadow(0, 0, 0, 3, k.AccentGlow)
	}
	h.Cursor(ui.CursorCrosshair)
	h.Children(func() { nui.Icon(c, "attach", sz*.6) })
	if h.Pressed() && s.link.from == "" {
		s.link = linkState{from: a.ID, x: n.X + n.W, y: n.Y + n.H/2}
		s.drag, s.pendingOpen, s.hoverID = dragState{}, "", ""
		s.lastInput = g.now
		g.linkOK = g.linkTargets()
	}
	if dx, dy, ok := h.Dragged(); ok && s.link.from == a.ID {
		s.link.x += dx
		s.link.y += dy
		s.link.over = g.targetAt(s.link.x, s.link.y)
		s.lastInput = g.now
	}
	// Pressed is false while the pointer is off the handle: the press holds
	// as long as PressedPointer says.
	_, _, ended := h.DragEnded()
	_, _, held := h.PressedPointer()
	if s.link.from == a.ID && (ended || h.PressCanceled() || !held) {
		over := s.link.over
		s.link = linkState{}
		s.suppressClick = true
		if over != "" && !h.PressCanceled() {
			s.dlg = attachDlg{open: true, id: a.ID, parent: over}
		}
	}
}

// handleSize is the handle's size in world units at zoom kq: 18 on screen,
// from 14 to 28 in the world.
func handleSize(kq float32) float32 { return min(28, max(14, 18/kq)) }

// linkLine draws the line from the handle to the pointer.
func (g *gview) linkLine() {
	c, k, s := g.c, g.k, g.s
	from := s.L.ByID[s.link.from]
	if from == nil {
		return
	}
	r := g.pos(from.ID, [4]float32{from.X, from.Y, from.W, from.H})
	x1, y1, x2, y2 := r[0]+r[2], r[1]+r[3]/2, s.link.x, s.link.y
	col := k.Accent
	if s.link.over == "" {
		col = k.Text3
	}
	v := s.v
	ui.Box(c).Absolute().Fill().IgnoreInput(true).ZIndex(5).Draw(func(p *ui.Painter, rr ui.Rect) {
		p.Transform(ui.Scaling(v.k, v.k).Then(ui.Translation(rr.X+v.tx, rr.Y+v.ty)), 0, 0, func() {
			px := 1 / v.k
			path := edgePath(edgeGeo{pts: [4]float32{x1, y1, x2, y2}, h: true})
			if s.link.over == "" {
				path.Dash(0, 6*px, 5*px)
			}
			p.StrokePath(path, 2*px, col)
			p.FillPath((&ui.Path{}).Circle(x2, y2, 5*px), col)
		})
	})
}

func agentByID(w *client.Workspace, id string) *client.Agent {
	for i := range w.Agents {
		if w.Agents[i].ID == id {
			return &w.Agents[i]
		}
	}
	return nil
}

// moveUnder opens the picker of the agents id may go under.
func (g *gview) moveUnder(id string) {
	g.s.dlg = attachDlg{open: true, id: id, pick: true}
}

// attach puts id under parent; ⌘Z puts it back (undo.go).
func (g *gview) attach(id, parent string) {
	g.s.dlg = attachDlg{}
	if a := g.findAgent(id); a != nil && a.Draft {
		g.undoDraftChange(nui.T("Move"), id)
		g.draftUnder(id, parent)
		return
	}
	g.undoAttach(id)
	g.attachNow(id, parent)
}

// attachNow puts a running agent under parent.
func (g *gview) attachNow(id, parent string) {
	g.p.App.Do(func(ctx context.Context, src client.Source) error {
		at, ok := src.(client.TeamAPI)
		if !ok {
			return errUnsupported
		}
		return at.AttachAgent(ctx, id, parent)
	}, nil)
}

// detach takes id from under its lead; ⌘Z puts it back (undo.go).
func (g *gview) detach(id string) {
	g.undoAttach(id)
	g.detachNow(id)
}

func (g *gview) detachNow(id string) {
	g.p.App.Do(func(ctx context.Context, src client.Source) error {
		at, ok := src.(client.TeamAPI)
		if !ok {
			return errUnsupported
		}
		return at.DetachAgent(ctx, id)
	}, nil)
}

// distinctNames names two agents for one sentence: by their names, and
// when those are the same ("Put Lead under Lead?") with their program and
// task too: "Lead · Claude Code (Passkey sign-in)".
func distinctNames(w *client.Workspace, a, b client.Agent) (string, string) {
	an, bn := nui.RoleName(a), nui.RoleName(b)
	if !strings.EqualFold(an, bn) {
		return an, bn
	}
	full := func(x client.Agent, name string) string {
		if x.ProgramName != "" {
			name += " · " + x.ProgramName
		}
		task := x.TaskDesc
		for _, t := range w.Tasks {
			if t.ID == x.TaskID && t.Title != "" {
				task = t.Title
			}
		}
		if task = strings.TrimSpace(strings.SplitN(task, "\n", 2)[0]); task != "" {
			if r := []rune(task); len(r) > 40 {
				task = string(r[:40]) + "…"
			}
			name += " (" + task + ")"
		}
		return name
	}
	return full(a, an), full(b, bn)
}

// attachDialog asks before a drop takes effect, or picks where to.
func (g *gview) attachDialog() {
	c, s, w := g.c, g.s, g.w
	d := &s.dlg
	if !d.open {
		return
	}
	a := g.findAgent(d.id)
	if a == nil {
		*d = attachDlg{}
		return
	}
	title := nui.T("Move under…")
	var p *client.Agent
	if !d.pick {
		if p = g.findAgent(d.parent); p == nil {
			*d = attachDlg{}
			return
		}
		an, pn := distinctNames(w, *a, *p)
		title = nui.T("Put {0} under {1}?", an, pn)
	}
	nui.Modal(c, &d.open, title, 460, func() {
		if d.pick {
			ui.Text(c, nui.T("Choose the agent {0} works under from now on.", nui.RoleName(*a))).FontSize(nui.FSSm).TextColor(g.k.Text)
			nui.Dropdown(c, &d.parent, g.targetOptions(a.ID), nui.DropdownOpts{Placeholder: nui.T("Choose an agent"), Width: 360})
			if d.parent != "" {
				p = agentByID(w, d.parent)
			}
		}
		if p != nil && !a.Draft {
			nui.Faint(c, g.attachWhat(a, p))
		}
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			*d = attachDlg{}
		}
		ui.Spacer(c)
		label := nui.T("Move")
		if d.pick {
			label = nui.T("Move here")
		}
		if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Disabled(d.parent == "").Clicked() {
			g.attach(d.id, d.parent)
		}
	})
	if !d.open {
		*d = attachDlg{}
	}
}

// attachWhat says what a move does beyond the line itself.
func (g *gview) attachWhat(a, p *client.Agent) string {
	team, lead := 0, false
	for _, x := range g.w.Agents {
		if x.TaskID == p.TaskID && x.Role != client.RoleSubagent && x.Role != client.RoleAdvisor {
			team++
		}
	}
	for _, t := range g.w.Tasks {
		if t.ID == a.TaskID && t.Lead == a.ID && a.TaskID != p.TaskID {
			lead = true
		}
	}
	others := 0
	for _, x := range g.w.Agents {
		if x.TaskID == a.TaskID && x.ID != a.ID && x.Role != client.RoleSubagent && x.Role != client.RoleAdvisor {
			others++
		}
	}
	switch {
	case lead && others > 0:
		return nui.T("Its whole team moves with it. Both agents are told.")
	case team <= 1:
		return nui.T("{0} becomes the lead of a team. Both agents are told.", nui.RoleName(*p))
	}
	return nui.T("Its agents move with it. Both agents are told.")
}

// targetOptions are the agents id may go under, for the picker.
func (g *gview) targetOptions(id string) []nui.Option {
	titles := map[string]string{}
	for _, t := range g.w.Tasks {
		titles[t.ID] = t.Title
	}
	var out []nui.Option
	for _, x := range g.w.Agents {
		if x.Role == client.RoleAdvisor || client.CanAttach(g.w, id, x.ID) != nil {
			continue
		}
		out = append(out, nui.Option{Value: x.ID, Label: nui.RoleName(x) + " · " + x.ProgramName, Logo: x.Icon, Hint: titles[x.TaskID]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Hint < out[j].Hint })
	return out
}
