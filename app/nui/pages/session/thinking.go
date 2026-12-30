package session

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// thinkingNow: the turn runs and the end of the conversation shows nothing
// of it working.
func thinkingNow(d *client.SessionDetail, sent *sentMsg) bool {
	if !d.Busy || d.Agent.Status == client.StatusWaiting {
		return false // idle, or waiting for the person (an approval)
	}
	if sent != nil && !sent.delivered && !sent.inTray() {
		return false // its own "Sending…" says it
	}
	if len(d.Items) == 0 {
		return sent != nil
	}
	it := &d.Items[len(d.Items)-1]
	switch it.Kind {
	case "user":
		return true
	case "tool":
		return it.Tool != nil && (it.Tool.Status == "completed" || it.Tool.Status == "failed")
	case "subagent":
		return it.Sub != nil && it.Sub.Status != client.StatusRunning
	}
	return false
}

// thinkingRow is the line.
func (cv *convo) thinkingRow() {
	k := nui.Tok()
	began := reads(cv, func(d *client.SessionDetail) time.Time { return turnStart(d.Items) })
	ui.DynamicOn(began.Get, func(t time.Time) {
		// The time moves as a drawing (nui.TickText): a repaint a second,
		// not a build of the whole conversation.
		at := func(now time.Time) (string, time.Duration) {
			text := nui.T("Thinking…")
			if t.IsZero() {
				return text, 0
			}
			if now.Sub(t) >= time.Second {
				text += " · " + spanText(now.Sub(t))
			}
			return text, nui.NextSecond(t, now)
		}
		text, _ := at(ui.Current().Now())
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Label(text).Children(func() {
			nui.PulseDot(8, k.Accent, 0.3, 1200*time.Millisecond)
			nui.TickText(nui.FSSm, k.Text3, "", at)
		})
	})
}
