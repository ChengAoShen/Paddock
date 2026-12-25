package home

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"paddock/app/client"
	"paddock/app/nui"
)

// Sending from the Overview's line to the Secretary Bot: a message shows
// in the widget from the moment it is sent, and several sent one after
// another go to the Hub in that order.

// botRoute is the Secretary Bot's conversation ("" without one).
func botRoute(w *client.Workspace) (session, route string) {
	if botOn(w) {
		session = w.Secretary.Session
		route = "/session/" + cmp.Or(session, "secretary")
	}
	return session, route
}

// botSent is a message sent from the widget that its conversation does not
// show yet.
type botSent struct {
	n  int
	in client.PromptInput
	// before is how many messages with its words the conversation had.
	before int
	told   bool // the Hub has it
}

// said is how many of the person's messages in d, waiting ones too, say
// text.
func said(d *client.SessionDetail, text string) int {
	n := 0
	if d != nil {
		for _, it := range d.Items {
			if it.Kind == "user" && strings.TrimSpace(it.Text) == text {
				n++
			}
		}
		for _, q := range d.Queue {
			if strings.TrimSpace(q.Text) == text {
				n++
			}
		}
	}
	return n
}

// send sends what the line holds to the Bot. A plan or a rule in it ("明天
// 14:30 交幻灯片") is the Bot's to propose (its propose_plan), with its own
// card to confirm (B14).
func (b *botView) send() {
	st := b.st
	text := strings.TrimSpace(st.comp.Text.Peek())
	in := client.PromptInput{Text: text}
	for _, at := range st.comp.Ats.List.Peek() {
		if at.Image() {
			in.Images = append(in.Images, client.ImageInput{Data: at.Data, Mime: at.Mime})
		} else {
			in.Files = append(in.Files, client.FileInput{Name: at.Name, Data: at.Data})
		}
	}
	st.comp.Clear()
	b.tell(in)
}

// tell sends in to the Bot's conversation and stays on the Overview.
func (b *botView) tell(in client.PromptInput) {
	st := b.st
	if b.session() == "" {
		return // the line shows only while the Bot is on
	}
	before := said(b.detail(), in.Text)
	for _, s := range st.sent.Peek() {
		if s.in.Text == in.Text {
			before++
		}
	}
	st.seq++
	st.sent.Set(append(slices.Clone(st.sent.Peek()), botSent{n: st.seq, in: in, before: before}))
	st.toEnd()
	st.next(b.p.App, b.session())
}

// next sends the first message the Hub does not have, then the one after.
func (st *state) next(a *nui.App, session string) {
	all := st.sent.Peek()
	i := slices.IndexFunc(all, func(s botSent) bool { return !s.told })
	if st.sending || i < 0 {
		return
	}
	st.sending = true
	now := all[i]
	a.DoErr(func(ctx context.Context, src client.Source) error { return src.Prompt(ctx, session, now.in) }, func(err error) {
		st.sending = false
		all := slices.Clone(st.sent.Peek())
		if err != nil {
			// Not sent: it goes back to the line, and what waited after it
			// (the error is said by DoErr).
			var back []string
			for _, s := range all {
				if !s.told {
					back = append(back, s.in.Text)
				}
			}
			if t := strings.TrimSpace(st.comp.Text.Peek()); t != "" {
				back = append(back, t)
			}
			st.sent.Set(slices.DeleteFunc(all, func(s botSent) bool { return !s.told }))
			st.comp.Text.Set(strings.Join(back, "\n"))
			return
		}
		for i := range all {
			all[i].told = all[i].told || all[i].n == now.n
		}
		st.sent.Set(all)
		a.Reload("session:" + session)
		st.next(a, session)
	})
}
