package graph

import (
	"context"
	"slices"
	"strings"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/addagent"
)

// ── Actions ──

func (g *gview) act(what, id string) {
	s, w, p := g.s, g.w, g.p
	s.menuOpen = ""
	var a *client.Agent
	for i := range w.Agents {
		if w.Agents[i].ID == id {
			a = &w.Agents[i]
		}
	}
	switch what {
	case "open":
		if a != nil {
			to := a.ID
			if a.Role == client.RoleSubagent && a.ParentID != "" {
				to = a.ParentID
			}
			p.Go("/session/" + to)
		}
	case "fork":
		var nid string
		p.App.Do(func(ctx context.Context, src client.Source) error {
			ops, ok := src.(client.TeamAPI)
			if !ok {
				return errUnsupported
			}
			var err error
			nid, err = ops.Fork(ctx, id, client.ForkInput{})
			return err
		}, func() {
			if nid != "" {
				p.Go("/session/" + nid)
			}
		})
	case "terminal":
		if t, ok := p.App.Backend().(nui.Terminals); ok {
			go func() {
				if err := t.OpenTerminal(id); err != nil {
					p.App.Update(func() { p.App.Toast(nui.ErrText(err)) })
				}
			}()
		}
	case "stop", "resume":
		p.App.Do(func(ctx context.Context, src client.Source) error { return src.Control(ctx, id, what) }, nil)
	case "move-under":
		g.moveUnder(id)
	case "detach":
		g.detach(id)
	case "rename":
		if a != nil {
			s.renaming, s.renameText = id, a.Name
		}
	case "addagent":
		addagent.Open(g.p.App, w, id)
	case "addadvisor":
		if a != nil {
			g.addAdvisor(a)
		}
	case "only":
		if a != nil {
			for _, t := range w.Tasks {
				if t.ID == a.TaskID {
					g.boardQuery(map[string]string{"project": t.ProjectID})
				}
			}
		}
	case "pin":
		SetPrefs(g.p.App, func(pr *Prefs) {
			if slices.Contains(pr.PinTop, id) {
				var out []string
				for _, x := range pr.PinTop {
					if x != id {
						out = append(out, x)
					}
				}
				pr.PinTop = out
			} else {
				pr.PinTop = append([]string{id}, pr.PinTop...)
			}
		})
		s.order = nil
		s.orderVer++
	case "revoke":
		p.App.Do(func(ctx context.Context, src client.Source) error {
			ap, ok := src.(client.SessionAPI)
			if !ok {
				return errUnsupported
			}
			return ap.SetMode(ctx, id, "ask", 0)
		}, nil)
	}
}

func (g *gview) rename(id, name string) {
	s := g.s
	s.renaming = ""
	var a *client.Agent
	for i := range g.w.Agents {
		if g.w.Agents[i].ID == id {
			a = &g.w.Agents[i]
		}
	}
	name = strings.TrimSpace(name)
	if a == nil || name == "" || name == a.Name {
		return
	}
	g.p.App.Do(func(ctx context.Context, src client.Source) error {
		r, ok := src.(client.SessionAPI)
		if !ok {
			return errUnsupported
		}
		return r.Rename(ctx, id, name)
	}, nil)
}

// tap is a click on a card: select it, which shows its side panel (in a
// narrow area its floating card; a phone's sheet).
func (g *gview) tap(n *Node) {
	s := g.s
	s.lastInput = g.now
	s.pendingOpen = ""
	if n == nil || n.Agent == nil {
		s.selected, s.sheet = "", ""
		return
	}
	if s.selected != n.Agent.ID {
		s.cardAt, s.line = "", ""
	}
	s.selected = n.Agent.ID
	if g.p.Phone && !n.Agent.Planned && !n.Agent.Draft {
		s.sheet = n.Agent.ID
	}
}

// doubleTap is a double click on a card: it opens its conversation (a
// teammate not started has none: the view goes to it).
func (g *gview) doubleTap(n *Node) {
	s := g.s
	s.pendingOpen = ""
	if n.Agent != nil && !n.Agent.Planned && !n.Agent.Draft {
		s.sheet = ""
		g.act("open", n.Agent.ID)
		return
	}
	k := s.v.k
	z := min(maxK, k*1.4)
	if k < 1.15 {
		z = 1.4
	}
	r := g.pos(n.ID, [4]float32{n.X, n.Y, n.W, n.H})
	s.markUser("view.go:1122")
	g.animateTo(g.centerOn(r[0], r[1], r[2], r[3], z), 300*time.Millisecond)
}
