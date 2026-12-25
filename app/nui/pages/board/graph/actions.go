package graph

import (
	"context"
	"slices"
	"strings"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── Actions ──

// session does something to a session through the source.
func (g *gview) session(fn func(ctx context.Context, ops client.SessionAPI) error) {
	g.p.App.Do(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.SessionAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return fn(ctx, ops)
	}, nil)
}

// team does something to a team or a draft through the source.
func (g *gview) team(fn func(ctx context.Context, ops client.TeamAPI) error, then func()) {
	g.p.App.Do(func(ctx context.Context, src client.Source) error {
		ops, ok := src.(client.TeamAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return fn(ctx, ops)
	}, then)
}

// hasTeam says whether the source has teams and drafts to change.
func (g *gview) hasTeam() bool {
	_, ok := g.p.App.Backend().Source().(client.TeamAPI)
	return ok
}

func (g *gview) act(what, id string) {
	s, p := g.s, g.p
	a := agentByID(g.w(), id)
	switch what {
	case "open":
		if a != nil {
			nui.OpenAgent(p.App, *a, false)
		}
	case "fork":
		var nid string
		g.team(func(ctx context.Context, ops client.TeamAPI) (err error) {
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
	case "move-under":
		g.moveUnder(id)
	case "detach":
		g.detach(id)
	case "rename":
		s.renaming.Set(id)
	case "addadvisor":
		if a != nil {
			g.addAdvisor(a)
		}
	case "only":
		if a != nil {
			if t := findTask(g.w(), a.TaskID); t != nil {
				g.boardQuery(map[string]string{"project": t.ProjectID})
			}
		}
	case "pin":
		pin := func(pr *Prefs) {
			if slices.Contains(pr.PinTop, id) {
				pr.PinTop = slices.DeleteFunc(pr.PinTop, func(x string) bool { return x == id })
			} else {
				pr.PinTop = append([]string{id}, pr.PinTop...)
			}
		}
		if pr := CurrentPrefs(p.App); pr.Sort == SortManual {
			// the person's order: it goes first there, the others as they are
			g.rearrange(func(pl *Place) {
				if region, tree := g.partOf(id); !slices.Contains(pr.PinTop, id) {
					pl.front(region, tree)
				}
			}, pin)
			return
		}
		s.order = nil
		SetPrefs(p.App, pin)
	case "revoke":
		g.session(func(ctx context.Context, ops client.SessionAPI) error { return ops.SetMode(ctx, id, "ask", 0) })
	}
}

func (g *gview) rename(id, name string) {
	if g.s.renaming.Peek() != id {
		return // let go already (Escape)
	}
	g.s.renaming.Set("")
	name = strings.TrimSpace(name)
	if a := agentByID(g.w(), id); a == nil || name == "" || name == a.Name {
		return
	}
	g.session(func(ctx context.Context, ops client.SessionAPI) error { return ops.Rename(ctx, id, name) })
}

// tap is a click on a card: select it, which shows its side panel (in a
// narrow area its floating card; a phone's sheet).
func (g *gview) tap(n Node) {
	s := g.s
	s.lastInput = g.now()
	if n.Agent == nil {
		s.selected.Set("")
		s.sheet.Set("")
		return
	}
	s.selected.Set(n.Agent.ID)
	if g.p.Phone && !n.Agent.Planned && !n.Agent.Draft {
		s.sheet.Set(n.Agent.ID)
	}
}

// doubleTap is a double click on a card: it opens its conversation (a
// teammate not started has none: the view goes to it).
func (g *gview) doubleTap(n Node) {
	s := g.s
	if n.Agent != nil && !n.Agent.Planned && !n.Agent.Draft {
		s.sheet.Set("")
		g.act("open", n.Agent.ID)
		return
	}
	k := s.view.Peek().k
	z := min(maxK, k*1.4)
	if k < 1.15 {
		z = 1.4
	}
	r := g.pos(n.ID)
	s.userView = true
	g.animateTo(g.centerOn(r[0], r[1], r[2], r[3], z), 300*time.Millisecond)
}
