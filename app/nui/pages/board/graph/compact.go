package graph

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// compactInput is the compact graph's input: none of the board's. No
// keys, no zoom or pan: a wheel goes on to the page around it.
func (g *gview) compactInput() {
	g.s.selected, g.s.pendingOpen = "", ""
}

// compactCatcher covers the compact graph: the cards under it show, take
// no clicks of their own (no menus, no selection, no dragging); a click
// opens the agent under it.
func (g *gview) compactCatcher() {
	c, s := g.c, g.s
	b := ui.ButtonBase(c.Key("compact-catch")).Absolute().Fill().ZIndex(50).Label(nui.T("Agent graph"))
	x, y, in := b.PointerPosition()
	var under *client.Agent
	if in && s.L != nil {
		under = g.agentAt(x, y)
	}
	if under != nil {
		b.Cursor(ui.CursorPointer).Tooltip(CardName(*under))
	}
	if b.Clicked() && under != nil {
		nui.OpenAgent(g.p.App, *under, nui.CmdClick(b))
	}
}

// agentAt is the agent whose card is at (x, y) on screen, if any.
func (g *gview) agentAt(x, y float32) *client.Agent {
	s := g.s
	gx, gy := (x-s.v.tx)/s.v.k, (y-s.v.ty)/s.v.k
	for i := len(s.L.Nodes) - 1; i >= 0; i-- {
		n := s.L.Nodes[i]
		if n.Agent != nil && !n.Ghost && hit(Rect{n.X, n.Y, n.W, n.H}, gx, gy, 0, 0) {
			return n.Agent
		}
	}
	return nil
}
