package session

import (
	"reflect"
	"time"

	s "github.com/egoist/mygo/style"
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

// allowancePanel is the waiting session's card, saying it once: who rests,
// until when, and Stop waiting (the conversation's line above it already
// says the allowance ran out; that Paddock goes on by itself is its
// tooltip).
func (cv *convo) allowancePanel() {
	k, phone := nui.Tok(), cv.p.Phone
	var last client.AllowanceWait
	wait := readsList(cv, func(d *client.SessionDetail) client.AllowanceWait {
		if d.Allowance != nil {
			last = *d.Allowance
		}
		return last
	})
	stop := func() ui.Element {
		return nui.Btn(nui.T("Stop waiting"), "", nui.BtnGhost, nui.BtnSm).Style(s.NoShrink(true)).OnClick(func() { cv.control("cancel") })
	}
	ui.DynamicOnFunc(wait.Get, func(a client.AllowanceWait) {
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
		kit.Fill(ui.Column().Style(s.Gap(4), s.Padding(8, 14)), k.FrostBG, nui.RCard).Style(s.BorderWidth(1), s.BorderColor(k.OrangeFG)).
			Label(nui.T("Waiting for allowance")).Tooltip(nui.T("Paddock continues this conversation by itself then.")).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				nui.Icon("clock", 14).Style(s.TextColor(k.OrangeFG))
				ui.Text(lines[0]).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				if cv.full && !phone {
					stop()
				}
			})
			for _, l := range lines[1:] {
				nui.Faint(l).Style(s.Margin(0, 0, 0, 22))
			}
			if cv.full && phone {
				// A phone's button on a row of its own, finger-sized.
				ui.Row().Style(s.Justify(s.End)).Children(func() { stop().Style(s.MinHeight(44)) })
			}
		})
	}, func(a, b client.AllowanceWait) bool { return reflect.DeepEqual(a, b) })
}
