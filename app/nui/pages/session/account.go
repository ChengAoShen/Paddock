package session

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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
		return nui.T("Claude Code sent nothing: this conversation began as {0}", began)
	}
	if now == "" {
		now = nui.T("another account")
	}
	return nui.T("Signed in as {0}; this conversation began as {1}", now, began)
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

// signInPanel is the held session's card: what happened, and the three
// ways on.
func signInPanel(c *ui.Context, p *nui.Page, d *client.SessionDetail, w *client.Workspace, full bool) {
	k := nui.Tok(c)
	h := d.SignIn
	a := d.Agent
	began, now := h.StartedAs, h.Now
	if began == "" {
		began = nui.T("another account")
	}
	if now == "" {
		now = nui.T("another account")
	}
	title := nui.T("This conversation began on another Claude account")
	body := nui.T("It began as {0}; you are signed in as {1}. Claude Code sends nothing of it from another account, so your message is kept here, unsent.", began, now)
	if !h.Refused {
		body = nui.T("It began as {0}; you are signed in as {1}. Claude Code would refuse to go on with it from this account, so nothing is sent until you choose.", began, now)
	}
	ui.Column(c).Gap(8).Padding(12, 14).Radius(nui.RCard).Background(k.FrostBG).Border(1, k.OrangeFG).MaxWidth(640).
		Label(title).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			nui.Icon(c, "person.crop.circle", 14).TextColor(k.OrangeFG)
			ui.Text(c, title).FontWeight(600).TextColor(k.Text)
		})
		ui.Text(c, body).FontSize(nui.FSSm).TextColor(k.Text2)
		if !full {
			return
		}
		ui.Row(c).Wrap().Gap(8).Children(func() {
			term, hasTerm := p.App.Backend().(nui.Terminals)
			here := w == nil || a.Device == "" || a.Device == w.Hub.Name
			if hasTerm && !p.Phone && here {
				b := nui.Btn(c, nui.T("Open in terminal to choose"), "terminal", nui.BtnPrimary, nui.BtnSm).
					Tooltip(nui.T("Claude Code's own interface asks which account to go on with"))
				if b.Clicked() {
					setView(p, a.ID, "terminal", "conversation", term)
				}
			}
			copyBtn := nui.Btn(c, nui.T("Continue in a copy"), "fork", nui.BtnDefault, nui.BtnSm).
				Tooltip(nui.T("A new session on the account you are signed in to, given this conversation's transcript"))
			if copyBtn.Clicked() {
				note := heldPrompt(d)
				goTo(p, func(ctx context.Context, s client.Source) (string, error) {
					t, err := teamOps(s)
					if err != nil {
						return "", err
					}
					return t.Handoff(ctx, a.ID, client.HandoffInput{Agent: a.Program, Model: a.Model, How: "history", Note: note})
				})
			}
			if nui.Btn(c, nui.T("Retry"), "restore", nui.BtnGhost, nui.BtnSm).Tooltip(nui.T("Send the kept message again")).Clicked() {
				id := a.ID
				queueDo(p, id, func(ctx context.Context, qo client.QueueOps) error { return qo.ResumeQueue(ctx, id) }, nil)
			}
		})
		nui.Faint(c, nui.T("Or sign in to {0} again (run claude, then /login), and press Retry.", began))
	})
}
