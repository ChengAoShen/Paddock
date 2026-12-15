package session

import (
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// Out of allowance: no account of the quota pool can serve the session's
// model until later. The turn ended; the conversation says so in one line
// ("Out of allowance, back at 23:05") and, while the session waits, a
// card says who rests and why, with Stop waiting. At that time Paddock
// tells the agent to go on, by itself.

// allowanceClock is when the allowance is back, as a person reads it:
// 15:04 today, else 01-02 15:04.
func allowanceClock(t time.Time) string {
	t = t.Local()
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("01-02 15:04")
}

// allowanceNote words an allowance line (client.Note, Kind "allowance").
func allowanceNote(n *client.Note) string {
	until, _ := time.Parse(time.RFC3339, n.Detail)
	switch n.Title {
	case client.AllowanceResumed:
		return nui.T("Allowance is back; continuing")
	case client.AllowanceCancelled:
		return nui.T("Stopped waiting for allowance")
	}
	if until.IsZero() {
		return nui.T("Out of allowance")
	}
	return nui.T("Out of allowance, back at {0}", allowanceClock(until))
}

// allowanceWhy words why an account cannot serve now.
func allowanceWhy(why string) string {
	switch why {
	case "used_up":
		return nui.T("used up")
	case "rate_limited":
		return nui.T("rate limited")
	case "sign_in":
		return nui.T("sign-in refused")
	case "busy":
		return nui.T("machine busy")
	}
	return nui.T("failing")
}

// allowancePanel is the waiting session's card, saying it once: who
// rests, until when, and Stop waiting (the conversation's line above it
// already says the allowance ran out; that Paddock goes on by itself is
// its tooltip).
func allowancePanel(c *ui.Context, p *nui.Page, d *client.SessionDetail, full bool) {
	k := nui.Tok(c)
	a := d.Allowance
	id := d.Agent.ID
	var lines []string
	for _, r := range a.Resting {
		line := r.Account + " · " + allowanceWhy(r.Why)
		if !r.Until.IsZero() {
			line += " · " + nui.T("until {0}", allowanceClock(r.Until))
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		lines = []string{nui.T("Out of allowance, back at {0}", allowanceClock(a.Until))}
	}
	stop := func(size nui.BtnSize) ui.Element {
		b := nui.Btn(c, nui.T("Stop waiting"), "", nui.BtnGhost, size).Shrink(0)
		if b.Clicked() {
			control(p, id, "cancel")
		}
		return b
	}
	kit.Fill(ui.Column(c).Gap(4).Padding(8, 14), k.FrostBG, nui.RCard).Border(1, k.OrangeFG).
		Label(nui.T("Waiting for allowance")).Tooltip(nui.T("Paddock continues this conversation by itself then.")).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			nui.Icon(c, "clock", 14).TextColor(k.OrangeFG)
			ui.Text(c, lines[0]).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).Shrink(1).MinWidth(0)
			if full && !p.Phone {
				stop(nui.BtnSm)
			}
		})
		for _, l := range lines[1:] {
			nui.Faint(c, l).Margin(0, 0, 0, 22)
		}
		if full && p.Phone {
			// A phone's button on a row of its own, finger-sized.
			ui.Row(c).Justify(ui.End).Children(func() { stop(nui.BtnSm).MinHeight(44) })
		}
	})
}
