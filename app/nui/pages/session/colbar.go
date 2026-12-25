package session

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// colBarH is the scroll bar's track height.
const colBarH = 14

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

// bar is the row's scroll bar, shown when the columns overflow: a glass
// strip under the row with one segment per column (the focused one's
// accented, a dot in the status colour where an agent works or waits for an
// approval) and a frame on the part in view. A drag along it scrolls the
// row; a click on a segment focuses that column. The scroll offset is the
// row's own (colState.scroll): the bar reads it and sets it.
func (v *colView) bar() {
	k, scroll := nui.Tok(), v.cs.scroll
	nui.Glass(ui.Row().Style(s.Padding(4, 8), s.Radius(nui.RTile), s.NoShrink(true))).Label(nui.T("Conversation columns")).Children(func() {
		track := ui.Row().Style(s.Grow(1), s.Height(colBarH), s.Gap(2), s.Align(s.Center))
		size := track.Size()
		// scale is the row's width for one of the bar's.
		content := func() float32 { return scroll.MaxX() + v.area() }
		scale := func() float32 { return content() / max(size.Get().Width, 1) }
		var from, at, moved float32
		track.OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				from, at, moved = ev.Window.X, scroll.X(), 0
			case ui.PointerMove:
				d := ev.Window.X - from
				moved = max(moved, max(d, -d))
				scroll.ScrollTo(min(max(at+d*scale(), 0), scroll.MaxX()), 0)
			case ui.PointerRelease:
				// One that stayed put is a click on a segment.
				if ids := v.ids.Peek(); moved < 4 {
					v.cs.set(v.p.App, ids, min(max(int(ev.X/max(size.Peek().Width, 1)*float32(len(ids))), 0), len(ids)-1))
				}
			}
		})
		track.Children(func() {
			ui.For(v.ids, func(id string) string { return id }, func(id string) {
				type look struct {
					name   string
					status client.Status
					dot    bool
					asks   bool
				}
				now := nui.Pick(v.p, func(w *client.Workspace) look {
					name, status, dot := colAgent(w, id)
					return look{name, status, dot, colApproval(w, id)}
				})
				kit.Fill(ui.Row().Style(s.Grow(1), s.Height(8)), k.Hairline, 4).Style(s.Justify(s.Center), s.Align(s.Center), s.When(func() bool { return v.here.Get() == id }, s.Background(k.Accent.Alpha(.55)))).
					Tooltip(func() string { return now.Get().name + " · " + nui.StatusText(now.Get().status) }).Children(func() {
					ui.DynamicOn(now.Get, func(l look) {
						if l.dot {
							col := nui.StatusColor(l.status)
							if l.asks {
								col = k.Orange // an approval waiting
							}
							nui.Dot(col, 5)
						}
					})
				})
			})
			left := func() float32 { return scroll.X() / scale() }
			ui.Box().Style(s.Position(s.Absolute), s.Left(left), s.Top(0), s.Width(func() float32 { return min(size.Get().Width-left(), v.area()/scale()) }), s.Height(colBarH), s.Radius(5), s.BorderWidth(1.5), s.BorderColor(k.Accent)).IgnoreInput(true)
		})
	})
}
