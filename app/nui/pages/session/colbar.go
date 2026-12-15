package session

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// colBarH is the scroll bar's track height.
const colBarH = 14

// colBar is the row's scroll bar, shown when the columns overflow: a glass
// strip under the row with one segment per column (the focused one's
// accented, a dot in the status colour where an agent works or waits for
// an approval) and a frame on the part in view. A drag along it scrolls
// the row; a click on a segment focuses that column. The scroll offset is
// the row's own (cs.scroll): the bar reads it and sets it.
func colBar(c *ui.Context, p *nui.Page, cs *colState, w *client.Workspace, area float32) {
	k := nui.Tok(c)
	n := len(cs.ids)
	content := cs.scroll.MaxX + area
	bar := nui.Glass(c, ui.Row(c).Padding(4, 8).Radius(nui.RTile).Shrink(0)).Label(nui.T("Conversation columns"))
	bar.Children(func() {
		track := ui.Row(c).Grow(1).Height(colBarH).Gap(2).AlignItems(ui.Center)
		tw := track.LayoutBounds().W
		if tw <= 0 {
			tw = area
		}
		if dx, _, ok := track.Dragged(); ok {
			cs.barDrag += max(dx, -dx)
			cs.scroll.X = min(max(cs.scroll.X+dx*content/tw, 0), cs.scroll.MaxX)
		}
		if track.Clicked() && cs.barDrag < 4 {
			x, _, _ := track.PointerPosition()
			cs.focus = min(max(int(x/tw*float32(n)), 0), n-1)
			cs.reveal = true
			cs.save(p.App)
			cs.show(p.App)
		}
		if !track.Pressed() {
			cs.barDrag = 0
		}
		track.Children(func() {
			for i, id := range cs.ids {
				seg := kit.Fill(ui.Row(c.Key(id)).Grow(1).Height(8), k.Hairline, 4).Justify(ui.Center).AlignItems(ui.Center)
				if i == cs.focus {
					seg.Background(k.Accent.Alpha(.55))
				}
				name, status, dot := colAgent(w, id)
				seg.Tooltip(name + " · " + nui.StatusText(status)).Children(func() {
					if dot {
						nui.Dot(c, colDotColor(c, w, id, status), 5)
					}
				})
			}
			x := cs.scroll.X / content * tw
			ui.Box(c).Absolute().Left(x).Top(0).Size(min(tw-x, area/content*tw), colBarH).Radius(5).
				Border(1.5, k.Accent).IgnoreInput(true)
		})
	})
}

// colAgent is a column's agent name and status, and whether it works or
// waits (the segment's dot).
func colAgent(w *client.Workspace, id string) (name string, status client.Status, dot bool) {
	name = id
	if w == nil {
		return
	}
	if i := slices.IndexFunc(w.Agents, func(a client.Agent) bool { return a.ID == id }); i >= 0 {
		a := w.Agents[i]
		name, status = a.Name, a.Status
	}
	dot = status == client.StatusRunning || status == client.StatusStarting || status == client.StatusWaiting || colApproval(w, id)
	return
}

func colApproval(w *client.Workspace, id string) bool {
	return w != nil && slices.ContainsFunc(w.Approvals, func(a client.Approval) bool { return a.SessionID == id })
}

// colDotColor is the dot's colour: orange for an approval waiting, else
// the status's.
func colDotColor(c *ui.Context, w *client.Workspace, id string, status client.Status) ui.Color {
	if colApproval(w, id) {
		return nui.Tok(c).Orange
	}
	return nui.StatusColor(c, status)
}
