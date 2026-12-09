package graph

import (
	"context"
	"time"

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
// is too narrow for the column (and on a phone) the selected card's sheet
// shows instead. A click selects a card, a double click opens its
// conversation, ⌘-click opens it beside (nui.OpenBeside), a click on the
// background lets go.

const (
	panelW = 300
	// dockMin is the narrowest Graph area the panel docks in: the column,
	// and a canvas that still shows a tree beside it.
	dockMin = 780
)

// selectedAgent is the selected agent, following a hand-off to the
// session in its place now.
func (g *gview) selectedAgent() *client.Agent {
	s := g.s
	for range 8 {
		var a *client.Agent
		for i := range g.w.Agents {
			if g.w.Agents[i].ID == s.selected {
				a = &g.w.Agents[i]
			}
		}
		if a == nil || a.HandedTo == "" {
			return a
		}
		s.selected = a.HandedTo
	}
	return nil
}

// keepVisible moves the view when a card is selected, or the canvas
// narrows for the panel, so that the selected card stays in it: a pan,
// only when the card would be hidden, never a zoom.
func (g *gview) keepVisible() {
	s := g.s
	if s.selected == s.panelFor && s.W == s.panelAtW {
		return
	}
	s.panelFor, s.panelAtW = s.selected, s.W
	r, ok := g.screenRect(s.selected)
	if !ok {
		return
	}
	if over := r.X + r.W + 16 - s.W; over > 0 {
		if r.X-over < 12 {
			over = r.X - 12 // a card too wide for the room left: its start stays in view
		}
		if over > 0 {
			// The person's view from now on: the page's own fit would put
			// the card back under the panel.
			s.markUser("keepVisible")
			v := s.v
			g.animateTo(viewT{k: v.k, tx: v.tx - over, ty: v.ty}, 250*time.Millisecond)
		}
	}
}

// sidePanel is the selected agent's docked column, beside the canvas.
func (g *gview) sidePanel() {
	c, k, s := g.c, g.k, g.s
	if s.selected == "" {
		s.panelFor = ""
		return
	}
	a := g.selectedAgent()
	if a == nil {
		s.selected, s.panelFor = "", ""
		return
	}
	g.keepVisible()
	panel := nui.Panel(c.Key("panel")).Width(panelW).Shrink(0).Margin(s.top(false), 12, 12, 0).Label(nui.T("Agent details"))
	panel.Children(func() {
		ui.Row(c).Gap(10).Padding(14, 10, 8, 16).AlignItems(ui.Center).Children(func() {
			nui.Mark(c, a.Icon, a.ProgramName, 30)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, CardName(*a)).FontSize(15).FontWeight(600).TextColor(k.Text).SingleLine()
				nui.Faint(c, modelLine(a, g.w, false)).SingleLine()
			})
			if nui.IconBtn(c, "xmark", nui.T("Close"), 12).Clicked() {
				s.selected, s.panelFor = "", ""
			}
		})
		nui.Scroll(c).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Gap(10).Padding(0, 16-nui.ScrollGutter, 14, 16).Children(func() { g.panelBody(a) })
		})
	})
}

func (g *gview) panelBody(a *client.Agent) {
	c, k, s, p := g.c, g.k, g.s, g.p
	ui.Row(c).Gap(6).Wrap().Children(func() {
		if n := g.approvals[a.ID]; n > 0 {
			pill(c, nui.T("Awaiting approval · {0}", n), nui.ToneWarn, nui.FSXs)
		} else {
			g.statePill(a, nui.FSXs)
		}
		if a.Mode == "bypass" {
			g.bypass(a, nui.FSXs)
		}
	})
	goal := a.TaskDesc
	if goal == "" {
		if t := findTask(g.w, a.TaskID); t != nil {
			goal = t.Title
		}
	}
	if goal != "" {
		ui.Column(c).Gap(2).Children(func() {
			nui.Faint(c, nui.T("Goal"))
			ui.Text(c, goal).FontSize(nui.FSSm).TextColor(k.Text).MaxLines(4)
		})
	}
	if a.Activity != "" && a.Activity != goal {
		ui.Text(c, ShortPaths(a.Activity)).FontSize(nui.FSSm).TextColor(k.Text2).MaxLines(2)
	}
	// The seat: another program or model in the same place. Not for a
	// program's own sub-agent nor a teammate not started.
	if !a.Planned && a.Role != client.RoleSubagent {
		id := a.ID
		d := nui.Load(p.App, "session:"+id, func(ctx context.Context, src client.Source) (*client.SessionDetail, error) {
			return src.Session(ctx, id)
		})
		seat := nui.Seat{Agent: *a}
		if d.Ready && d.Value != nil {
			seat.Own, seat.Busy = d.Value.Models, d.Value.Busy
		}
		ui.Column(c).Gap(6).Children(func() {
			ch := nui.SeatPicker(c, p, seat, nui.SeatOpts{Stack: true, Disabled: !g.canFull})
			nui.ApplySeat(p.App, id, ch)
			nui.Faint(c, nui.T("Its place stays: name, role, team, queue and goal."))
		})
	}
	if h := g.hist[a.ID]; len(h) > 0 {
		ui.Column(c).Gap(2).Children(func() {
			nui.Faint(c, nui.T("Earlier in this place"))
			for _, x := range h {
				x := x
				b := ui.ButtonBase(c.Key("h:"+x.ID)).MinHeight(30).Padding(0, 6).Gap(8).Radius(nui.RBtn).Justify(ui.Start).
					Label(x.ProgramName).Tooltip(nui.T("Open conversation"))
				if b.Hovered() {
					b.Background(k.Hover)
				}
				if b.Clicked() {
					p.Go("/session/" + x.ID)
				}
				b.Children(func() {
					nui.Logo(c, x.Icon, x.ProgramName, 14)
					line := x.ProgramName
					if m := client.ModelLabel(nil, x.Model); m != "" {
						line += " · " + m
					}
					ui.Text(c, line).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
					ui.Text(c, nui.AgoText(x.Updated)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(0)
				})
			}
		})
	}
	if a.Planned {
		return
	}
	ui.Row(c).Gap(8).Wrap().MarginTop(2).Children(func() {
		if nui.Btn(c, nui.T("Open conversation"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
			g.act("open", a.ID)
		}
		if g.canFull {
			switch a.Status {
			case client.StatusRunning, client.StatusStarting, client.StatusWaiting, client.StatusIdle, client.StatusQueued:
				if nui.Btn(c, nui.T("Stop"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					g.act("stop", a.ID)
				}
			case client.StatusStopped, client.StatusError:
				if nui.Btn(c, nui.T("Resume"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					g.act("resume", a.ID)
				}
			}
		}
		n := s.L.ByID[a.ID]
		if n != nil {
			more := nui.Btn(c, nui.T("More"), "more", nui.BtnDefault, nui.BtnSm)
			more.PopoverMenuButton(func(m *ui.Menu) { g.menuItems(m, n, a) }, nui.MenuLook(c, ui.PopoverMenuButtonOptions{}))
		}
	})
}

// openBeside opens an agent's conversation beside the one shown (⌘-click):
// nui.OpenBeside, once the side-by-side columns set it; until then the
// conversation opens as with a double click.
func (g *gview) openBeside(n *Node) {
	if n == nil || n.Agent == nil || n.Agent.Planned {
		return
	}
	if nui.OpenBeside != nil {
		nui.OpenBeside(g.p.App, n.Agent.ID)
		return
	}
	g.act("open", n.Agent.ID)
}
