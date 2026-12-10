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
	c.After(time.Second)
	text := nui.T("Thinking…")
	if t := turnStart(d.Items); !t.IsZero() && time.Since(t) >= time.Second {
		text += " · " + spanText(time.Since(t))
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Label(text).Children(func() {
		dot := ui.Box(c).Size(8, 8).Radius(4).Background(k.Accent).Shrink(0)
		dot.Opacity(0.3 + 0.7*dot.Loop("pulse", 1200*time.Millisecond, ui.Bounce(ui.EaseInOut)))
		ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine()
	})
}
