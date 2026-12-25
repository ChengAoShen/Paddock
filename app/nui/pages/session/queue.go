package session

import (
	"context"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// maxQueued is how many waiting messages the queue tray lists; the rest
// are counted.
const maxQueued = 3

// The messages waiting for their turn, a line each: the first few, then how
// many more. Each can be sent now (into the running turn when the agent
// takes that, else the turn stops for it), moved, taken back into the
// composer to change (Edit, when the draft is empty) or taken back for
// good. Paused (the turn was stopped), its head says so with Resume.

// queueOnComposer is the queue tray on the composer's top edge: as wide, its
// top corners rounded, its bottom the composer's top.
func (cv *convo) queueOnComposer() {
	k := nui.Tok()
	kit.Fill(ui.Column().Style(s.Width(s.Fill), s.MaxWidth(colW)), k.GlassBG, 16, 16, 0, 0).Style(s.BorderWidth(1), s.BorderColor(k.GlassBorder), s.Margin(0, 0, -1, 0), s.Padding(2, 0)).
		Label(nui.T("Queued")).Children(cv.queueLines)
}

// queuedAt is a message waiting, and its place among them.
type queuedAt struct {
	client.QueuedPrompt
	I, N int
}

// queueLines are the queue tray's lines: its head, then a line a message.
func (cv *convo) queueLines() {
	k := nui.Tok()
	paused := func() bool { d := cv.d(); return d.QueuePaused && !(d.SignIn != nil && d.SignIn.Held) }
	n := func() int { return len(cv.d().Queue) }
	stripRow().Style(s.MinHeight(26)).Children(func() {
		nui.Icon(func() string {
			if paused() {
				return "pause"
			}
			return "clock"
		}, 12).Style(s.TextColor(k.Text3))
		nui.Faint(func() string {
			head := nui.T("Queued")
			if paused() {
				head = nui.T("Queue paused")
			}
			if n() > 1 {
				head += " · " + strconv.Itoa(n())
			}
			return head
		}).Style(s.NoShrink(true))
		ui.Spacer()
		if cv.full {
			ui.Show(paused, func() {
				b := nui.Btn(nui.T("Resume queue"), "", nui.BtnGhost, nui.BtnXs).OnClick(func() {
					cv.session(func(ctx context.Context, q client.SessionAPI) error { return q.ResumeQueue(ctx, cv.id) })
				})
				if cv.p.Phone {
					b.Style(s.MinHeight(44))
				}
			})
		}
	})
	ui.ForStore(func() []queuedAt {
		q := cv.d().Queue
		out := make([]queuedAt, 0, maxQueued)
		for i := range q[:min(len(q), maxQueued)] {
			out = append(out, queuedAt{q[i], i, len(q)})
		}
		return out
	}, func(q queuedAt) string { return q.ID }, cv.queuedLine)
	ui.Show(func() bool { return n() > maxQueued }, func() {
		stripRow().Style(s.MinHeight(24)).Children(func() {
			nui.Faint(func() string { return nui.T("+{0} more queued", n()-maxQueued) })
		})
	})
}

// queuedLine is a message waiting for its turn, one line of the tray: its
// text, then Send now, Edit, up, down and the cross.
func (cv *convo) queuedLine(st *ui.Store[queuedAt]) {
	k, cp, phone := nui.Tok(), cv.st.comp, cv.p.Phone
	qid := st.Peek().ID
	q := func(fn func(q *queuedAt) bool) *ui.Memo[bool] { return st.Select(fn) }
	unqueue := func(then func()) {
		cv.app.Do(func(ctx context.Context, src client.Source) error { return src.Unqueue(ctx, cv.id, qid) }, func() {
			if then != nil {
				then()
			}
			cv.reload()
		})
	}
	move := func(by int) func() {
		return func() {
			to := st.Peek().I + by
			cv.session(func(ctx context.Context, q client.SessionAPI) error { return q.MoveQueued(ctx, cv.id, qid, to) })
		}
	}
	// A phone's buttons are a finger wide.
	icon := func(name, label string, do func()) func() {
		size := float32(11)
		if phone {
			size = 30
		}
		return func() { nui.IconBtn(name, label, size).Style(s.NoShrink(true)).OnClick(do) }
	}
	btn := func(label string, do func()) {
		b := nui.Btn(label, "", nui.BtnGhost, nui.BtnXs).Style(s.NoShrink(true)).OnClick(do)
		if phone {
			b.Style(s.MinHeight(44))
		}
	}
	// A note of Paddock's that waits (a team's brief, a review) is said to
	// be Paddock's, never shown as the person's words, and is not theirs to
	// edit.
	own := q(func(q *queuedAt) bool { _, note := client.ReadPaddockNote(q.Text); return !note })
	stripRow().Style(s.MinHeight(30), s.Gap(4)).Children(func() {
		ui.Text(st.Select(func(q *queuedAt) string { return queuedText(q.QueuedPrompt) })).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0)).
			Tooltip(st.Select(func(q *queuedAt) string { return q.Text }))
		if !cv.full {
			return
		}
		btn(nui.T("Send now"), func() {
			cv.app.Do(func(ctx context.Context, src client.Source) error {
				q, ok := src.(client.SessionAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return q.SendQueued(ctx, cv.id, qid, "")
			}, func() { cv.list.ScrollToEnd(); cv.reload() })
		})
		plain := q(func(q *queuedAt) bool { return q.Text != "" && q.Images == 0 && q.Files == 0 })
		ui.Show(func() bool { return plain.Get() && own.Get() && cp.empty() }, func() {
			btn(nui.T("Edit"), func() {
				text := st.Peek().Text
				unqueue(func() {
					if cp.empty() {
						cp.text.Set(text)
					}
				})
			})
		})
		ui.Show(q(func(q *queuedAt) bool { return q.I > 0 }), icon("chevron.up", nui.T("Move up"), move(-1)))
		ui.Show(q(func(q *queuedAt) bool { return q.I < q.N-1 }), icon("chevron.down", nui.T("Move down"), move(1)))
		icon("xmark", nui.T("Remove"), func() { unqueue(nil) })()
	})
}

// queuedText is a waiting message in a line.
func queuedText(q client.QueuedPrompt) string {
	text := q.Text
	if note, ok := client.ReadPaddockNote(text); ok {
		text = nui.T("From Paddock") + " · " + strings.TrimSpace(note.Body)
	}
	if m := q.Images + q.Files; m > 0 {
		if text != "" {
			text += " · "
		}
		text += nui.T("{0} attachments", m)
	}
	return text
}
