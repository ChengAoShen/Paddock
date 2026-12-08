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

// queueRows are the rows for the messages waiting for their turn: the
// first few, then a count of the rest.
func queueRows(q []client.QueuedPrompt) []row {
	var out []row
	for i := range q {
		if i == maxQueued {
			out = append(out, row{kind: rowMore, n: len(q) - maxQueued, key: "\x00more"})
			break
		}
		out = append(out, row{kind: rowQueued, q: &q[i], key: "q" + q[i].ID})
	}
	return out
}

// queuedBubble is a message waiting for its turn: a muted bubble at the
// right, labelled Queued, that can be taken back (the cross) or taken
// back into the composer to change (Edit, when the draft is empty).
func queuedBubble(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, q *client.QueuedPrompt, full bool) {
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
				if text != "" && q.Images == 0 && q.Files == 0 && cp.empty() {
					if nui.Btn(c, nui.T("Edit"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
						unqueue(func() {
							if cp.empty() {
								cp.text = text
							}
						})
					}
				}
				if nui.IconBtn(c, "xmark", nui.T("Remove"), 11).Clicked() {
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

// moreQueued counts the waiting messages beyond those listed.
func moreQueued(c *ui.Context, n int) {
	ui.Row(c).Justify(ui.End).Children(func() {
		nui.Faint(c, nui.T("+{0} more queued", n))
	})
}
