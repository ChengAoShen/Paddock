package nui

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The marks of an agent's state (0.0.26), by what the person does about
// it, each a shape of its own and not only a color: a turning ring works
// (leave it), an orange dot waits for the person (rows show how many, a
// badge), a blue dot has something new they have not read, a red "!"
// stopped with an error, a grey ring was stopped half way. Idle and read
// has none: nothing to do, nothing to see. The sidebar, the board, the
// graph and the phone's Teams all draw these.

// StateKind is a mark, the more urgent the greater: a folded row shows the
// greatest under it.
type StateKind int

const (
	MarkNone StateKind = iota
	MarkStopped
	MarkWorking
	MarkUnread
	MarkError
	MarkWaiting
)

// MarkOfStatus is a status's mark, without what is unread.
func MarkOfStatus(s client.Status) StateKind {
	switch s {
	case client.StatusRunning, client.StatusStarting:
		return MarkWorking
	case client.StatusWaiting:
		return MarkWaiting
	case client.StatusError:
		return MarkError
	case client.StatusStopped:
		return MarkStopped
	}
	return MarkNone
}

// MarkOf is an agent's mark, followed.
func (a *App) MarkOf(ag client.Agent) StateKind { return markOf(ag, a.Unread(ag.ID)) }

func markOf(ag client.Agent, unread bool) StateKind {
	m := MarkOfStatus(ag.Shown())
	if ag.Background {
		m = max(m, MarkWorking)
	}
	if unread {
		m = max(m, MarkUnread)
	}
	return m
}

// Unread: the agent wrote to the person, or ended a turn, since they last
// opened its conversation (or read its report).
func (a *App) Unread(id string) bool { return a.unreadMap()[id] }

// unreadMap are the conversations Unread says yes of.
func (a *App) unreadMap() map[string]bool {
	m := map[string]bool{}
	for _, it := range slices.Backward(a.Inbox()) { // the first item of a session counts
		m[it.SessionID] = it.Reason == client.InboxFinished || it.Reason == client.InboxMessage
	}
	return m
}

// StateText says a mark in words (its tooltip).
func StateText(m StateKind) string {
	switch m {
	case MarkStopped:
		return T("Stopped half way: send a message to go on")
	case MarkWorking:
		return T("Working")
	case MarkUnread:
		return T("New, not read yet")
	case MarkError:
		return T("Stopped with an error")
	case MarkWaiting:
		return T("Waiting for you")
	}
	return T("Idle: its work is done, send a message to go on")
}

// AgentMark draws an agent's mark.
func (a *App) AgentMark(ag client.Agent, size float32) ui.Element {
	return StateMark(a.MarkOf(ag), size)
}

// StateMark draws a mark in a box of size, empty for MarkNone so that rows
// line up.
func StateMark(m StateKind, size float32) ui.Element {
	k := Tok()
	switch m {
	case MarkWorking:
		return workingRing(size+2, k.Green).Style(style.Margin(-1)).Tooltip(StateText(m))
	case MarkWaiting:
		return Dot(k.Orange, size).Tooltip(StateText(m))
	case MarkUnread:
		return Dot(k.Accent, size).Tooltip(StateText(m))
	case MarkError:
		// "!": a bar and its point.
		return ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Tooltip(StateText(m)).Draw(func(p *ui.Painter, r ui.Rect) {
			w := r.W * .32
			x := r.X + (r.W-w)/2
			p.Fill(ui.Rect{X: x, Y: r.Y - r.H*.12, W: w, H: r.H * .72}, k.Red, w/2)
			p.Fill(ui.Rect{X: x, Y: r.Y + r.H*.78, W: w, H: w}, k.Red, w/2)
		})
	case MarkStopped:
		return ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.BorderWidth(max(1, size*.2)), style.BorderColor(k.Text3), style.NoShrink(true)).Tooltip(StateText(m))
	}
	return ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true))
}

// workingRing is a ring with a gap that turns while something works; still
// where motion is reduced or the view is out of sight.
func workingRing(size float32, col style.Color) ui.Element {
	const turn = 1200 * time.Millisecond
	shown := ViewShown()
	return ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		at := float64(0)
		if !p.ReduceMotion() && shown() {
			at = float64(p.Now().Sub(pulseEpoch)%turn) / float64(turn) * 2 * math.Pi
			p.AnimationFrameRate(pulseFPS)
		}
		w := r.W * .2
		rad, cx, cy := float64(r.W-w)/2, float64(r.X+r.W/2), float64(r.Y+r.H/2)
		path := &ui.Path{}
		const steps, arc = 18, 1.5 * math.Pi
		for i := 0; i <= steps; i++ {
			t := at + arc*float64(i)/steps
			x, y := float32(cx+rad*math.Cos(t)), float32(cy+rad*math.Sin(t))
			if i == 0 {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
		}
		p.StrokePath((&ui.Path{}).Circle(r.X+r.W/2, r.Y+r.H/2, float32(rad)), w, col.Alpha(.22))
		p.StrokePath(path, w, col)
	})
}
