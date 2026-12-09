package session

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// maxQueued is how many waiting messages the conversation lists; the
// rest are counted.
const maxQueued = 3

// queueRows are the rows for the messages waiting for their turn: a note
// when they are paused, the first few, then a count of the rest.
func queueRows(d *client.SessionDetail) []row {
	q := d.Queue
	var out []row
	if d.Allowance != nil { // its card says until when, and Stop waiting
		out = append(out, row{kind: rowAllow, key: "\x00allowance"})
	}
	switch {
	case d.SignIn != nil && d.SignIn.Held: // held for the sign-in: its card says why and how on
		out = append(out, row{kind: rowSignIn, key: "\x00signin"})
	case d.QueuePaused && len(q) > 0:
		out = append(out, row{kind: rowPaused, key: "\x00paused"})
	}
	for i := range q {
		if i == maxQueued {
			out = append(out, row{kind: rowMore, n: len(q) - maxQueued, key: "\x00more"})
			break
		}
		out = append(out, row{kind: rowQueued, q: &q[i], i: i, n: len(q), key: "q" + q[i].ID})
	}
	return out
}

// queueDo does something to the queue of session id and shows the result.
func queueDo(p *nui.Page, id string, fn func(ctx context.Context, q client.QueueOps) error, then func()) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		q, ok := s.(client.QueueOps)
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

// queuedBubble is a message waiting for its turn: a muted bubble at the
// right, labelled Queued. It can be sent now (into the running turn when
// the agent takes that, else the turn stops for it), moved before or
// after its neighbours, taken back into the composer to change (Edit,
// when the draft is empty) or taken back for good (the cross).
func queuedBubble(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, q *client.QueuedPrompt, i, n int, full bool) {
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
		b := nui.Btn(c, label, "", nui.BtnGhost, nui.BtnSm)
		if p.Phone {
			b.MinHeight(44)
		}
		return b
	}
	ui.Row(c).Justify(ui.End).Children(func() {
		ui.Column(c).MaxWidthPercent(70).Padding(8, 8, 10, 14).Gap(4).Radius(16, 16, 4, 16).Background(k.Well).
			Border(1, k.Hairline).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				nui.Icon(c, "clock", 12).TextColor(k.Text3)
				nui.Faint(c, nui.T("Queued")).Shrink(0)
				ui.Spacer(c)
				if !full {
					return
				}
				if btn(nui.T("Send now")).Clicked() {
					queueDo(p, id, func(ctx context.Context, qo client.QueueOps) error { return qo.SendQueued(ctx, id, qid, "") },
						func() { st.list.ScrollToEnd() })
				}
				if text != "" && q.Images == 0 && q.Files == 0 && cp.empty() {
					if btn(nui.T("Edit")).Clicked() {
						unqueue(func() {
							if cp.empty() {
								cp.text = text
							}
						})
					}
				}
				if i > 0 && icon("chevron.up", nui.T("Move up")).Clicked() {
					queueDo(p, id, func(ctx context.Context, qo client.QueueOps) error { return qo.MoveQueued(ctx, id, qid, i-1) }, nil)
				}
				if i < n-1 && icon("chevron.down", nui.T("Move down")).Clicked() {
					queueDo(p, id, func(ctx context.Context, qo client.QueueOps) error { return qo.MoveQueued(ctx, id, qid, i+1) }, nil)
				}
				if icon("xmark", nui.T("Remove")).Clicked() {
					unqueue(nil)
				}
			})
			if text != "" {
				ui.Text(c, text).FontSize(nui.FSSm).LineHeight(1.45).TextColor(k.Text2)
			}
			if n := q.Images + q.Files; n > 0 {
				nui.Faint(c, nui.T("{0} attachments", n))
			}
		})
	})
}

// pausedQueue says the waiting messages are held back since the turn was
// stopped, with the way on: Resume (the next message sent does it too).
func pausedQueue(c *ui.Context, p *nui.Page, d *client.SessionDetail, full bool) {
	k := nui.Tok(c)
	id := d.Agent.ID
	ui.Row(c).Justify(ui.End).Gap(6).AlignItems(ui.Center).Children(func() {
		nui.Icon(c, "pause", 12).TextColor(k.Text3)
		nui.Faint(c, nui.T("Queue paused")).Shrink(0)
		if !full {
			return
		}
		b := nui.Btn(c, nui.T("Resume queue"), "", nui.BtnGhost, nui.BtnSm)
		if p.Phone {
			b.MinHeight(44)
		}
		if b.Clicked() {
			queueDo(p, id, func(ctx context.Context, qo client.QueueOps) error { return qo.ResumeQueue(ctx, id) }, nil)
		}
	})
}

// moreQueued counts the waiting messages beyond those listed.
func moreQueued(c *ui.Context, n int) {
	ui.Row(c).Justify(ui.End).Children(func() {
		nui.Faint(c, nui.T("+{0} more queued", n))
	})
}
