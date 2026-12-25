package graph

import (
	"context"
	"reflect"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The selected agent's side panel: a column docked at the right edge of
// the Graph's area, which takes its own width while a card is selected
// (the canvas is that much narrower, so it covers no card), the glass
// panel of the app's other side columns. It shows the agent's program,
// model, state and goal, the seat picker (another program or model in the
// same place), its hand-off history and the usual actions. Where the area
// is too narrow for the column a small card floats beside the selected
// one instead (popCard: the essentials, the rest under "⋯"); on a phone
// the selected card's sheet shows. A click selects a card, a double click opens its
// conversation, ⌘-click opens it beside (nui.OpenBeside), a click on the
// background lets go.

const (
	panelW = 300
	// dockMin is the narrowest Graph area the panel docks in: the column,
	// and a canvas that still shows a tree beside it.
	dockMin = 780
	// popW is the floating card's width (popCard).
	popW = 264
)

// selectedAgent is the selected agent (or draft), following a hand-off to
// the session in its place now.
func (g *gview) selectedAgent() *client.Agent {
	id := g.s.selected.Get()
	for range 8 {
		a := g.findAgent(id)
		if a == nil || a.HandedTo == "" {
			return a
		}
		id = a.HandedTo
	}
	return nil
}

// keepVisible moves the view when a card is selected, or the canvas
// narrows for the panel, so that the selected card stays in it: a pan,
// only when the card would be hidden, never a zoom.
func (g *gview) keepVisible() {
	s, id := g.s, g.s.selected.Peek()
	if id == s.panelFor && s.W == s.panelAtW {
		return
	}
	s.panelFor, s.panelAtW = id, s.W
	r, ok := g.screenRect(id)
	if !ok {
		return
	}
	// a card too wide for the room left: its start stays in view
	if over := min(r.X+r.W+16-s.W, r.X-12); over > 0 {
		// The person's view from now on: the page's own fit would put
		// the card back under the panel.
		s.userView = true
		v := s.view.Peek()
		g.animateTo(viewT{k: v.k, tx: v.tx - over, ty: v.ty}, 250*time.Millisecond)
	}
}

// panelKey is whose side card shows, and which of its kinds.
type panelKey struct {
	id             string
	draft, planned bool
}

// ofSelected makes body for the selected agent, anew for another one.
func (g *gview) ofSelected(body func(c panelKey, a func() client.Agent)) {
	ui.DynamicOn(func() panelKey {
		if a := g.selectedAgent(); a != nil {
			return panelKey{a.ID, a.Draft, a.Planned}
		}
		return panelKey{}
	}, func(c panelKey) {
		if c.id != "" {
			body(c, g.agent(c.id))
		}
	})
}

// who is the side card's head: the agent's mark, name and line.
func (g *gview) who(a func() client.Agent, size, fs float32, line func(client.Agent) string, more func()) {
	type mark struct{ icon, name string }
	ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
		ui.DynamicOn(func() mark { return mark{a().Icon, a().ProgramName} }, func(m mark) { nui.Mark(m.icon, m.name, size) })
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Text(func() string { return CardName(a()) }).Style(style.FontSize(fs), style.FontWeight(600), style.TextColor(g.k.Text), style.SingleLine(true))
			nui.Faint(func() string { return line(a()) }).Style(style.SingleLine(true))
		})
		more()
	})
}

func (g *gview) modelOf(a client.Agent) string { return modelLine(&a, g.w(), false) }

// sidePanel is the selected agent's docked column, beside the canvas.
func (g *gview) sidePanel() {
	g.ofSelected(func(c panelKey, a func() client.Agent) {
		nui.Panel().Style(style.Width(panelW), style.NoShrink(true), style.Margin(g.s.top(false), 12, 12, 0)).Label(nui.T("Agent details")).Children(func() {
			ui.Column().Style(style.Padding(14, 10, 8, 16), style.NoShrink(true)).Children(func() {
				g.who(a, 30, 15, g.modelOf, func() {
					nui.IconBtn("xmark", nui.T("Close"), 12).OnClick(func() { g.s.selected.Set("") })
				})
			})
			nui.Scroll().Style(style.Shrink(1), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Gap(10), style.Padding(0, 16-nui.ScrollGutter, 14, 16)).Children(func() {
					switch {
					case c.draft:
						g.draftBody(c.id)
					case c.planned:
						ui.Text(nui.T("Planned: not started yet")).Style(style.FontSize(nui.FSSm), style.TextColor(g.k.Text2))
					default:
						g.cardBody(c.id, a)
					}
				})
			})
			ui.Column().Style(style.Padding(8, 12, 12, 12), style.NoShrink(true)).Children(func() { g.lineBox(c.id, a) })
		})
	})
}

// seatAndHistory are the docked card's seat picker and hand-off history,
// under the rest.
func (g *gview) seatAndHistory(id string, a func() client.Agent) {
	k, p := g.k, g.p
	// The seat: another program or model in the same place. Not for a
	// program's own sub-agent.
	ui.Show(func() bool { return a().Role != client.RoleSubagent }, func() {
		d := nui.Load(p, "session:"+id, func(ctx context.Context, src client.Source) (*client.SessionDetail, error) {
			return src.Session(ctx, id)
		})
		seat := func() nui.Seat {
			seat := nui.Seat{Agent: a()}
			if v := d.Value(); v != nil {
				seat.Own, seat.Busy = v.Models, v.Busy
			}
			return seat
		}
		ui.Column().Style(style.Gap(6)).Children(func() {
			ui.DynamicOn(g.full, func(full bool) {
				nui.SeatPicker(p, seat, nui.SeatOpts{Stack: true, Disabled: !full}, func(ch nui.SeatChange) { nui.ApplySeat(p.App, id, ch) })
			})
			nui.Faint(nui.T("Its place stays: name, role, team, queue and goal."))
		})
	})
	earlier := ui.NewMemoFunc(func() []client.Agent { return g.f().hist[id] }, func(a, b []client.Agent) bool { return reflect.DeepEqual(a, b) })
	ui.Show(func() bool { return len(earlier.Get()) > 0 }, func() {
		ui.Column().Style(style.Gap(2)).Children(func() {
			nui.Faint(nui.T("Earlier in this place"))
			ui.For(earlier, func(x client.Agent) string { return x.ID }, func(x client.Agent) {
				line := x.ProgramName
				if m := client.ModelLabel(nil, x.Model); m != "" {
					line += " · " + m
				}
				lineButton(x.ProgramName, 30, 8, func() {
					nui.Logo(x.Icon, x.ProgramName, 14)
					ui.Text(line).Style(one, style.FontSize(nui.FSSm), style.TextColor(k.Text), style.Grow(1))
					ui.Text(p.AgoText(x.Updated)).Style(style.FontSize(nui.FSXs), style.TextColor(k.Text3), style.SingleLine(true), style.NoShrink(true))
				}).Tooltip(nui.T("Open conversation")).OnClick(func() { p.Go("/session/" + x.ID) })
			})
		})
	})
}

// openBeside opens an agent's conversation beside the one shown (⌘-click):
// nui.OpenBeside, once the side-by-side columns set it; until then the
// conversation opens as with a double click.
func (g *gview) openBeside(n Node) {
	if n.Agent == nil || n.Agent.Planned || n.Agent.Draft {
		return
	}
	if nui.OpenBeside != nil {
		nui.OpenBeside(g.p.App, n.Agent.ID)
		return
	}
	g.act("open", n.Agent.ID)
}

// beside is where a w wide card goes beside card id's: where it covers
// least of the others (popPlace). Followed; el is the card placed.
func (g *gview) beside(id string, w float32, el *ui.Element) func() style.Transform {
	return func() style.Transform {
		s := g.s
		v, L, size := s.view.Get(), s.lay.Get(), g.size.Get()
		h := float32(150)
		if el.Valid() {
			if b := el.Size().Get(); b.Height > 0 {
				h = b.Height
			}
		}
		on := func(id string) Rect {
			r := g.pos(id)
			return Rect{v.tx + r[0]*v.k, v.ty + r[1]*v.k, r[2] * v.k, r[3] * v.k}
		}
		var others []Rect
		for _, n := range L.Nodes {
			if n.ID != id {
				others = append(others, on(n.ID))
			}
		}
		x, y := popPlace(on(id), others, w, h, size.Width, size.Height, s.top(false))
		return style.Transform{X: x, Y: y}
	}
}

// popCard is the selected agent in a small card beside its own, where the
// Graph's area is too narrow for the docked panel: its name, program and
// model, state, what it is doing, "Open conversation" and the rest under
// "⋯". It is the panel's stand-in, not a popup: it stays, beside its card
// as the view moves, until a click elsewhere or Escape lets go; selecting
// another card moves it.
func (g *gview) popCard() {
	s := g.s
	g.ofSelected(func(c panelKey, a func() client.Agent) {
		if L := s.lay.Peek(); L.ByID[c.id] == nil {
			return
		}
		var el ui.Element
		// the menus' panel: blurred, so the canvas behind never reads through
		nui.MenuGlass(ui.Column().Ref(&el).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(popW), style.Padding(12, 14), style.Gap(8))).
			Style(style.ZIndex(20), ui.LivePose(g.beside(c.id, popW, &el))).Label(nui.T("Agent details")).
			OnPointer(func(ui.PointerEvent) {}) // a press on the card stays in it
		s.pop = el
		ui.OnCleanup(func() {
			if s.pop == el { // the next one may be made already
				s.pop = ui.Element{}
			}
		})
		el.Children(func() {
			if c.draft {
				// a draft's editor, scrolled in the room the area has
				ui.Text(func() string { return CardName(a()) }).Style(style.FontSize(nui.FS), style.FontWeight(600), style.TextColor(g.k.Text), style.SingleLine(true))
				nui.Scroll().Style(style.MaxHeight(func() float32 { return max(200, g.size.Get().Height-s.top(false)-60) })).Children(func() {
					ui.Column().Style(style.Gap(10)).Children(func() { g.draftBody(c.id) })
				})
				return
			}
			g.who(a, 28, nui.FS, func(a client.Agent) string { return a.ProgramName + " · " + g.modelOf(a) }, func() {})
			if c.planned {
				panelPill(nui.T("Planned"), nui.ToneGray)
				return
			}
			g.compactBody(c.id, a)
			g.lineBox(c.id, a)
		})
	})
}

// popPlace is where a w × h card goes beside the rectangle r in a W × H
// area whose top band (the toolbar) is top high: on the side of r (right,
// left, below, above) where it fits and covers least of the other cards
// (the first of those on a tie), inside the area; never over r while a
// side has room.
func popPlace(r Rect, others []Rect, w, h, W, H, top float32) (x, y float32) {
	const gap, m = 10, 8
	clampX := func(x float32) float32 { return max(m, min(x, W-w-m)) }
	clampY := func(y float32) float32 { return max(top, min(y, H-h-m)) }
	type spot struct {
		x, y float32
		fits bool
	}
	spots := []spot{
		{r.X + r.W + gap, clampY(r.Y), r.X+r.W+gap+w <= W-m},
		{r.X - gap - w, clampY(r.Y), r.X-gap-w >= m},
		{clampX(r.X), r.Y + r.H + gap, r.Y+r.H+gap+h <= H-m},
		{clampX(r.X), r.Y - gap - h, r.Y-gap-h >= top},
	}
	best, bestA := -1, float32(0)
	for i, sp := range spots {
		if !sp.fits {
			continue
		}
		var a float32
		for _, o := range others {
			ox := min(sp.x+w, o.X+o.W) - max(sp.x, o.X)
			oy := min(sp.y+h, o.Y+o.H) - max(sp.y, o.Y)
			if ox > 0 && oy > 0 {
				a += ox * oy
			}
		}
		if best < 0 || a < bestA {
			best, bestA = i, a
		}
	}
	if best >= 0 {
		return spots[best].x, spots[best].y
	}
	// no side has room (a card zoomed past the area): the wider side
	if r.X+r.W/2 < W/2 {
		return clampX(r.X + r.W + gap), clampY(r.Y)
	}
	return clampX(r.X - gap - w), clampY(r.Y)
}
