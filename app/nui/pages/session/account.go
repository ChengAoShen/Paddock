package session

import (
	"cmp"
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// A Claude Code conversation belongs to the account it began on: Claude
// Code sends nothing of it from another sign-in. When it refused a turn,
// or the session was resumed under another sign-in, the session holds its
// prompts and the page says so, with the ways out: Claude Code's own
// interface in the terminal (which asks which account to use), a copy of
// the conversation (a new session seeded with its transcript), or signing
// back in to the first account and pressing Retry.

// accountNote words an account line: who the conversation began as and
// who is signed in now; a refusal says nothing was sent.
func accountNote(n *client.Note) string {
	began, now := n.Title, n.Detail
	if began == "" {
		began = nui.T("another account")
	}
	if n.Severity == "error" {
		return nui.T("Not sent: this conversation began as {0}", began)
	}
	if now == "" {
		now = nui.T("another account")
	}
	return nui.T("Signed in as {0}, but this conversation began as {1}", now, began)
}

// accountName is an account in a line: its name, or "Own login" for the
// program's own (agentd names it "own").
func accountName(s string) string {
	if s == "" || s == "own" {
		return nui.T("Own login")
	}
	return s
}

// accountSwitchNote words a direct conversation's move to another account,
// or between direct and the gateway (client.Note, Kind "account_switch"):
// "Moved from A to B (A's 5-hour allowance is used up, back at 16:00)".
func accountSwitchNote(n *client.Note) string {
	from, to := accountName(n.Detail), accountName(n.Title)
	switch n.Why {
	case "quota":
		window := nui.T("allowance")
		switch n.Window {
		case "5h":
			window = nui.T("5-hour allowance")
		case "week":
			window = nui.T("weekly allowance")
		}
		if n.Until.IsZero() {
			return nui.T("Moved from {0} to {1} ({0}'s {2} is used up)", from, to, window)
		}
		return nui.T("Moved from {0} to {1} ({0}'s {2} is used up, back at {3})", from, to, window, allowanceClock(n.Until))
	case "back":
		return nui.T("Allowance is back: moved to {0}", to)
	case "refused":
		return nui.T("{0} could not go on with this conversation: going on through the quota pool, on the same vendor's accounts", from)
	case "model":
		model := nui.ProgramModelName(n.Model)
		if n.Route == "gateway" {
			return nui.T("Moved to {0} (quota pool)", model)
		}
		return nui.T("Moved to {0} (on {1})", model, to)
	}
	return nui.T("Moved from {0} to {1}", from, to)
}

// signInTip adds who a Claude Code session began as, and who is signed in
// now when that is someone else, to tip.
func signInTip(tip string, a client.Agent) string {
	if a.StartedAs != "" {
		tip += "\n" + nui.T("Started as {0}", a.StartedAs)
	}
	if a.SignedInAs != "" {
		tip += "\n" + nui.T("Now signed in as {0}", a.SignedInAs)
	}
	return tip
}

// heldPrompt is the text of the prompt held for the sign-in, if it is
// still in the queue.
func heldPrompt(d *client.SessionDetail) string {
	for _, q := range d.Queue {
		if d.SignIn != nil && q.ID == d.SignIn.Prompt {
			return q.Text
		}
	}
	return ""
}

// signInPanel is the held session's card: what happened, and the three ways
// on.
func (cv *convo) signInPanel() {
	k := nui.Tok()
	var last client.SignInHold
	hold := reads(cv, func(d *client.SessionDetail) client.SignInHold {
		if d.SignIn != nil {
			last = *d.SignIn
		}
		return last
	})
	here := nui.Pick(cv.p, func(w *client.Workspace) bool {
		a := cv.ag.Get()
		return w == nil || a.Device == "" || a.Device == w.Hub.Name
	})
	ui.DynamicOn(hold.Get, func(h client.SignInHold) {
		began, now := cmp.Or(h.StartedAs, nui.T("another account")), cmp.Or(h.Now, nui.T("another account"))
		title := nui.T("This conversation began on another Claude account")
		body := nui.T("It began as {0}, but you are signed in as {1}. Nothing is sent until you choose.", began, now)
		if h.Refused {
			body = nui.T("It began as {0}, but you are signed in as {1}. Your message is kept here, unsent.", began, now)
		}
		kit.Fill(ui.Column().Style(s.Gap(8), s.Padding(12, 14)), k.FrostBG, nui.RCard).Style(s.BorderWidth(1), s.BorderColor(k.OrangeFG), s.MaxWidth(640)).Label(title).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				nui.Icon("person.crop.circle", 14).Style(s.TextColor(k.OrangeFG))
				ui.Text(title).Style(s.FontWeight(600), s.TextColor(k.Text))
			})
			ui.Text(body).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
			if !cv.full {
				return
			}
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				if term, ok := cv.app.Backend().(nui.Terminals); ok && !cv.p.Phone {
					ui.Show(here, func() {
						nui.Btn(nui.T("Open in terminal to choose"), "terminal", nui.BtnPrimary, nui.BtnSm).Tooltip(nui.T("Claude Code asks which account to use")).OnClick(func() { cv.setView("terminal", term) })
					})
				}
				nui.Btn(nui.T("Continue in a copy"), "fork", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("A new conversation on your current account, with this transcript")).OnClick(func() {
					d := cv.d()
					a, note := d.Agent, heldPrompt(d)
					goTo(cv.p, func(ctx context.Context, src client.Source) (string, error) {
						t, err := teamOps(src)
						if err != nil {
							return "", err
						}
						return t.Handoff(ctx, a.ID, client.HandoffInput{Agent: a.Program, Model: a.Model, How: "history", Note: note})
					})
				})
				nui.Btn(nui.T("Retry"), "restore", nui.BtnGhost, nui.BtnSm).Tooltip(nui.T("Send the kept message again")).OnClick(func() {
					cv.session(func(ctx context.Context, q client.SessionAPI) error { return q.ResumeQueue(ctx, cv.id) })
				})
			})
			nui.Faint(nui.T("Or sign in to {0} again with claude /login, then press Retry.", began))
		})
	})
}
