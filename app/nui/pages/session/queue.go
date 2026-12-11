package session

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// maxQueued is how many waiting messages the queue tray lists; the rest
// are counted.
const maxQueued = 3

// queueRows are the conversation's rows for why its messages wait: the
// allowance waited for, the Claude sign-in held. (The messages themselves
// are in the queue tray over the composer: dock.go.)
func queueRows(d *client.SessionDetail) []row {
	var out []row
	if d.Allowance != nil { // its card says until when, and Stop waiting
		out = append(out, row{kind: rowAllow, key: "\x00allowance"})
	}
	if d.SignIn != nil && d.SignIn.Held { // held for the sign-in: its card says why and how on
		out = append(out, row{kind: rowSignIn, key: "\x00signin"})
	}
	return out
}

// queueDo does something to the queue of session id and shows the result.
func queueDo(p *nui.Page, id string, fn func(ctx context.Context, q client.SessionAPI) error, then func()) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		q, ok := s.(client.SessionAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return fn(ctx, q)
	}, func() {
		if then != nil {
			then()
		}
		p.App.Reload("session:" + id)
	})
}

// queuedLine is a message waiting for its turn, one line of the queue
// tray: its text, then Send now, Edit, up, down and the cross.
func queuedLine(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, q *client.QueuedPrompt, i, n int, full bool) {
	k := nui.Tok(c)
	cp := &st.comp
	id, qid, text := d.Agent.ID, q.ID, q.Text
	unqueue := func(then func()) {
		p.App.Do(func(ctx context.Context, s client.Source) error { return s.Unqueue(ctx, id, qid) },
			func() {
				if then != nil {
					then()
				}
				p.App.Reload("session:" + id)
			})
	}
	// A phone's buttons are a finger wide.
	icon := func(name, label string) ui.Element {
		if p.Phone {
			return nui.IconBtn(c, name, label, 30)
		}
		return nui.IconBtn(c, name, label, 11)
	}
	btn := func(label string) ui.Element {
		b := nui.Btn(c, label, "", nui.BtnGhost, nui.BtnXs).Shrink(0)
		if p.Phone {
			b.MinHeight(44)
		}
		return b
	}
	// A note of Paddock's that waits (a team's brief, a review) is said
	// to be Paddock's, never shown as the person's words, and is not
	// theirs to edit.
	note, fromPaddock := client.ReadPaddockNote(text)
	stripRow(c).MinHeight(30).Gap(4).Children(func() {
		shown := text
		if fromPaddock {
			shown = nui.T("From Paddock") + " · " + strings.TrimSpace(note.Body)
		}
		if m := q.Images + q.Files; m > 0 {
			if shown != "" {
				shown += " · "
			}
			shown += nui.T("{0} attachments", m)
		}
		ui.Text(c, shown).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(text)
		if !full {
			return
		}
		if btn(nui.T("Send now")).Clicked() {
			queueDo(p, id, func(ctx context.Context, qo client.SessionAPI) error { return qo.SendQueued(ctx, id, qid, "") },
				func() { st.list.ScrollToEnd() })
		}
		if text != "" && !fromPaddock && q.Images == 0 && q.Files == 0 && cp.empty() {
			if btn(nui.T("Edit")).Clicked() {
				unqueue(func() {
					if cp.empty() {
						cp.text = text
					}
				})
			}
		}
		if i > 0 && icon("chevron.up", nui.T("Move up")).Clicked() {
			queueDo(p, id, func(ctx context.Context, qo client.SessionAPI) error { return qo.MoveQueued(ctx, id, qid, i-1) }, nil)
		}
		if i < n-1 && icon("chevron.down", nui.T("Move down")).Clicked() {
			queueDo(p, id, func(ctx context.Context, qo client.SessionAPI) error { return qo.MoveQueued(ctx, id, qid, i+1) }, nil)
		}
		if icon("xmark", nui.T("Remove")).Clicked() {
			unqueue(nil)
		}
	})
}
