package session

import (
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// While the agent works and nothing of what it does shows yet (the
// person's message is the last thing, or a step ended and the next has
// not come), the conversation ends in a quiet line, a pulsing dot and
// "Thinking… · 12 s", so it never looks as if nothing happens. It goes
// as soon as a reply, a thought or a step shows.

// thinkingNow: the turn runs and the end of the conversation shows
// nothing of it working.
func thinkingNow(d *client.SessionDetail, st *state) bool {
	if !d.Busy || d.Agent.Status == client.StatusWaiting {
		return false // idle, or waiting for the person (an approval)
	}
	if m := st.comp.sent; m != nil && !m.delivered {
		return false // its own "Sending…" says it
	}
	if len(d.Items) == 0 {
		return st.comp.sent != nil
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
func thinkingRow(c *ui.Context, st *state, d *client.SessionDetail) {
	k := nui.Tok(c)
	t := turnStart(d.Items)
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
	text, _ := at(c.Now())
	ui.Row(c).Gap(8).AlignItems(ui.Center).Label(text).Children(func() {
		nui.PulseDot(c, 8, k.Accent, 0.3, 1200*time.Millisecond)
		nui.TickText(c, nui.FSSm, k.Text3, "", at)
	})
}
