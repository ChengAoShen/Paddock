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

	"github.com/egoist/mygo/style"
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

// canLink says whether an agent's card offers the handle.
func (g *gview) canLink(n Node) bool {
	a := n.Agent
	if a == nil || !g.full() || n.Ghost || a.Role == client.RoleSubagent || n.Kind == KindSub || IsAdvisor(a) {
		return false
	}
	if a.Draft {
		return g.canDraft() // a draft goes under an agent or a draft (drafts.go)
	}
	return g.hasTeam()
}

// linkTargets are the agents the line's agent may go under, while a line
// is drawn.
func (g *gview) linkTargets() map[string]bool {
	id := g.s.link.Get().from
	if id == "" {
		return nil
	}
	ok := map[string]bool{}
	from := g.findAgent(id)
	for _, n := range g.s.lay.Get().Nodes {
		switch {
		case n.Agent == nil:
		case from != nil && from.Draft:
			if g.draftMayGoUnder(id, n.Agent) {
				ok[n.Agent.ID] = true
			}
		case !IsAdvisor(n.Agent) && client.CanAttach(g.w(), id, n.Agent.ID) == nil:
			ok[n.Agent.ID] = true
		}
	}
	return ok
}

// targetAt is the agent card under a world point that the line's agent
// may go under.
func (g *gview) targetAt(x, y float32) string {
	ok := g.linkOK.Get()
	for _, n := range g.s.lay.Peek().Nodes {
		if n.Agent != nil && ok[n.Agent.ID] && x >= n.X && x <= n.X+n.W && y >= n.Y && y <= n.Y+n.H {
			return n.Agent.ID
		}
	}
	return ""
}

// handle is a card's round handles' size in world units: 18 on screen, from
// 14 to 28 in the world; handleRim their border's. Followed.
func (g *gview) handle() float32    { return min(28, max(14, 18/g.kq.Get())) }
func (g *gview) handleRim() float32 { return max(1, 1.5/g.kq.Get()) }

// linkHandle is the round handle on a card's edge a line is dragged from.
func (g *gview) linkHandle(id string, n *ui.Memo[Node]) {
	k, s := g.k, g.s
	linking := func() bool { return s.link.Get().from == id }
	hot := style.Of(style.Background(k.Accent), style.TextColor(k.AccentInk), style.Shadow(style.BoxShadow{Spread: 3, Color: k.AccentGlow}))
	// Inside the card's edge: the pointer stays over the card on its way.
	handle := kit.Fill(ui.ButtonBase().Style(style.Position(style.Absolute), style.Right(times(g.handle, .25)), style.Top(func() float32 { return (n.Get().H - g.handle()) / 2 }), style.Width(g.handle), style.Height(g.handle)), k.SegOn, 14).
		Style(style.ZIndex(4), style.BorderWidth(g.handleRim), style.BorderColor(k.Accent), style.TextColor(k.Accent), style.Cursor(style.CursorCrosshair), style.Hover(hot), style.When(linking, hot)).
		Label(nui.T("Put under another agent"))
	g.tip(handle, words(nui.T("Drag onto another agent to put it under that one"))).
		Children(func() { icon("attach", times(g.handle, .6)) }).
		OnPointer(func(e ui.PointerEvent) {
			l := s.link.Peek()
			s.lastInput = g.now()
			switch {
			case e.Kind == ui.PointerPress && e.Button == 0:
				r := g.pos(id)
				s.at = e.Window
				g.unhover()
				s.link.Set(linkState{from: id, x: r[0] + r[2], y: r[1] + r[3]/2})
			case e.Kind == ui.PointerMove && l.from == id:
				v := s.view.Peek().k
				l.x, l.y = l.x+(e.Window.X-s.at.X)/v, l.y+(e.Window.Y-s.at.Y)/v
				s.at = e.Window
				l.over = g.targetAt(l.x, l.y)
				s.link.Set(l)
			case e.Kind != ui.PointerMove && l.from == id:
				s.link.Set(linkState{})
				if l.over != "" && e.Kind == ui.PointerRelease {
					g.askAttach(id, l.over)
				}
			}
		})
}

// linkLine draws the line from the handle to the pointer.
func (g *gview) linkLine() {
	k, s := g.k, g.s
	line := g.layer().Style(style.ZIndex(zLink)).Draw(func(p *ui.Painter, b ui.Rect) {
		l, px := s.link.Peek(), 1/s.view.Peek().k
		r := ui.Untrack(func() [4]float32 { return g.pos(l.from) })
		col := k.Accent
		if l.over == "" {
			col = k.Text3
		}
		g.paintWorld(p, b, func() {
			path := edgePath(edgeGeo{pts: [4]float32{r[0] + r[2], r[1] + r[3]/2, l.x, l.y}, h: true})
			if l.over == "" {
				path.Dash(0, 6*px, 5*px)
			}
			p.StrokePath(path, 2*px, col)
			p.FillPath((&ui.Path{}).Circle(l.x, l.y, 5*px), col)
		})
	})
	repaints(line, func() { s.link.Get(); s.view.Get(); s.tick.Get() })
}

func agentByID(w *client.Workspace, id string) *client.Agent {
	for i := range w.Agents {
		if w.Agents[i].ID == id {
			return &w.Agents[i]
		}
	}
	return nil
}

// attach puts id under parent; ⌘Z puts it back (undo.go).
func (g *gview) attach(id, parent string) {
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
	g.team(func(ctx context.Context, ops client.TeamAPI) error { return ops.AttachAgent(ctx, id, parent) }, nil)
}

// detach takes id from under its lead; ⌘Z puts it back (undo.go).
func (g *gview) detach(id string) {
	g.undoAttach(id)
	g.detachNow(id)
}

func (g *gview) detachNow(id string) {
	g.team(func(ctx context.Context, ops client.TeamAPI) error { return ops.DetachAgent(ctx, id) }, nil)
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

// askAttach asks before a drop takes effect.
func (g *gview) askAttach(id, parent string) {
	a, p := g.findAgent(id), g.findAgent(parent)
	if a == nil || p == nil {
		return
	}
	an, pn := distinctNames(g.w(), *a, *p)
	g.attachDialog(id, nui.T("Put {0} under {1}?", an, pn), nui.T("Move"), ui.NewSignal(parent), nil)
}

// moveUnder opens the picker of the agents id may go under.
func (g *gview) moveUnder(id string) {
	a := g.findAgent(id)
	if a == nil {
		return
	}
	parent, name := ui.NewSignal(""), nui.RoleName(*a)
	g.attachDialog(id, nui.T("Move under…"), nui.T("Move here"), parent, func(d *gview) {
		ui.Text(nui.T("Choose the agent {0} works under from now on.", name)).Style(style.FontSize(nui.FSSm), style.TextColor(d.k.Text))
		nui.Dropdown(parent, func() []nui.Option { return d.targetOptions(id) }, nui.DropdownOpts{Placeholder: nui.T("Choose an agent"), Width: 360}, nil)
	})
}

// attachDialog asks to put id under parent, chosen in body (nil: already);
// ok is its button.
func (g *gview) attachDialog(id, title, ok string, parent *ui.Signal[string], body func(d *gview)) {
	g.dialog(func(d *gview, open *ui.Signal[bool]) {
		nui.Modal(open, title, 460, func(func()) {
			if body != nil {
				body(d)
			}
			// what the move does, once it is known where
			nui.ShownLine(func() string {
				a, p := d.findAgent(id), agentByID(d.w(), parent.Get())
				if a == nil || p == nil || a.Draft {
					return ""
				}
				return d.attachWhat(a, p)
			}, nil, style.FontSize(nui.FSSm), style.TextColor(d.k.Text3))
		}, func(done func()) {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(ok, "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool { return parent.Get() == "" }).OnClick(func() {
				done()
				g.attach(id, parent.Peek())
			})
		})
	})
}

// attachWhat says what a move does beyond the line itself.
func (g *gview) attachWhat(a, p *client.Agent) string {
	team, lead := 0, false
	for _, x := range g.w().Agents {
		if x.TaskID == p.TaskID && x.Role != client.RoleSubagent && x.Role != client.RoleAdvisor {
			team++
		}
	}
	for _, t := range g.w().Tasks {
		if t.ID == a.TaskID && t.Lead == a.ID && a.TaskID != p.TaskID {
			lead = true
		}
	}
	others := 0
	for _, x := range g.w().Agents {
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
	for _, t := range g.w().Tasks {
		titles[t.ID] = t.Title
	}
	var out []nui.Option
	for _, x := range g.w().Agents {
		if x.Role == client.RoleAdvisor || client.CanAttach(g.w(), id, x.ID) != nil {
			continue
		}
		out = append(out, nui.Option{Value: x.ID, Label: nui.RoleName(x) + " · " + x.ProgramName, Logo: x.Icon, Hint: titles[x.TaskID]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Hint < out[j].Hint })
	return out
}
