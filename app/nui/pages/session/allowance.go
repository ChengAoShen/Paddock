package session

import (
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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

// allowancePanel is the waiting session's card: until when, who rests and
// why, and Stop waiting.
func allowancePanel(c *ui.Context, p *nui.Page, d *client.SessionDetail, full bool) {
	k := nui.Tok(c)
	a := d.Allowance
	id := d.Agent.ID
	ui.Column(c).Gap(6).Padding(10, 14).Radius(nui.RCard).Background(k.FrostBG).Border(1, k.OrangeFG).MaxWidth(640).
		Label(nui.T("Waiting for allowance")).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			nui.Icon(c, "clock", 14).TextColor(k.OrangeFG)
			ui.Text(c, nui.T("Out of allowance, back at {0}", allowanceClock(a.Until))).FontSize(nui.FSSm).TextColor(k.Text).Shrink(1)
		})
		for _, r := range a.Resting {
			line := r.Account + " · " + allowanceWhy(r.Why)
			if !r.Until.IsZero() {
				line += " · " + nui.T("until {0}", allowanceClock(r.Until))
			}
			nui.Faint(c, line)
		}
		nui.Faint(c, nui.T("Paddock continues this conversation by itself then."))
		if !full {
			return
		}
		ui.Row(c).Justify(ui.End).Children(func() {
			b := nui.Btn(c, nui.T("Stop waiting"), "", nui.BtnGhost, nui.BtnSm)
			if p.Phone {
				b.MinHeight(44)
			}
			if b.Clicked() {
				control(p, id, "cancel")
			}
		})
	})
}
