package session

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// sentMsg is the person's message on its way: shown at the end of the
// conversation as "Sending…" until the Hub has it, or "Not sent", with
// Retry, when it refused it or could not be reached. A step of its way is a
// new value.
type sentMsg struct {
	in     client.PromptInput
	text   string
	ats    []nui.Attachment
	picked []string
	err    string // why it was not sent; "" while sending
	// delivered: the Hub took it; at is when, or when it left. It stays
	// shown until the conversation has it (arrived), or sentWait has gone
	// by. users is how many of the person's messages the conversation had
	// before it.
	delivered bool
	at        time.Time
	users     int
	// resuming: the agent was stopped, so it starts first
	resuming bool
	// queues: the agent works and the message waits for its turn, so it
	// shows in the queue tray from the start, not in the conversation
	queues bool
}

// sentWait is how long a message the Hub took stays shown while its
// conversation does not have it yet.
const sentWait = 20 * time.Second

// userItems counts the person's messages among items.
func userItems(items []client.Item) int {
	n := 0
	for i := range items {
		if items[i].Kind == "user" {
			n++
		}
	}
	return n
}

// inTray: m shows in the queue tray, not at the end of the conversation. Not
// sent, it is in the conversation, with why.
func (m *sentMsg) inTray() bool { return m.queues && m.err == "" }

// arrived: the conversation has m now, among its items or in its queue (its
// line there shows it, and "Sending…" under the conversation as well would
// show the one message twice). The Hub's copy may come before its answer.
func (m *sentMsg) arrived(d *client.SessionDetail) bool {
	if m.err != "" {
		return false
	}
	same := func(text string, at time.Time) bool {
		return strings.TrimSpace(text) == strings.TrimSpace(m.text) && !at.Before(m.at.Add(-time.Minute))
	}
	for i := range d.Queue {
		if q := &d.Queue[i]; q.ID == m.in.ID || same(q.Text, q.Time) && (m.text != "" || q.Images+q.Files > 0) {
			return true
		}
	}
	more := userItems(d.Items) > m.users
	if m.delivered && more {
		return true
	}
	for i := len(d.Items) - 1; i >= 0; i-- {
		if it := &d.Items[i]; it.Kind == "user" {
			return (m.delivered || more) && m.text != "" && same(it.Text, it.Time)
		}
	}
	return false
}

// send sends the draft and what is attached; how is how it reaches an agent
// that is working (a client.Deliver constant; empty queues it). The
// composer empties at once.
func (cv *convo) send(how string) {
	cp, d := cv.st.comp, cv.d()
	text, ats, picked := cp.text.Peek(), cp.ats.List.Peek(), cp.picked
	if q, ok := btwQuestion(text); ok {
		// "/btw …" is a side question: not for this conversation (side.go).
		cp.text.Set("")
		cp.dismissed.Set("")
		cv.askSide(q)
		return
	}
	if to, rest, ok := teamTarget(d, text); ok && (rest != "" || len(ats) > 0) {
		cv.sendTeam(to, rest)
		return
	}
	in := client.PromptInput{Text: text, Paths: mentionedPaths(text, picked), Delivery: how}
	for _, at := range ats {
		if at.Image() {
			in.Images = append(in.Images, client.ImageInput{Data: at.Data, Mime: at.Mime})
		} else {
			in.Files = append(in.Files, client.FileInput{Name: at.Name, Data: at.Data})
		}
	}
	// One id for the message, kept by Retry: the Hub takes it once.
	in.ID = fmt.Sprintf("m%x", time.Now().UnixNano())
	cp.clear()
	cv.list.ScrollToEnd()
	cv.deliver(sentMsg{in: in, text: text, ats: ats, picked: picked, users: userItems(d.Items), resuming: d.Agent.Status == client.StatusStopped})
}

// deliver sends m to the session and keeps it shown until it is in.
func (cv *convo) deliver(m sentMsg) {
	cp := cv.st.comp
	m.err, m.delivered, m.at = "", false, time.Now()
	m.queues = m.in.Delivery == client.DeliverQueue && cv.working()
	cp.sent.Set(&m)
	cp.sending.Set(true)
	c := ui.Current()
	cv.app.DoErr(func(ctx context.Context, src client.Source) error { return src.Prompt(ctx, cv.id, m.in) }, func(err error) {
		cp.sending.Set(false)
		if cur := cp.sent.Peek(); cur == nil || cur.in.ID != m.in.ID {
			cv.reload()
			return
		}
		if err != nil {
			m.err = nui.ErrText(err)
			cp.sent.Set(&m)
			return
		}
		// shown until the conversation has it: taken away now, it was gone a
		// moment before the Hub's copy came
		m.delivered, m.at = true, time.Now()
		kept := m
		cp.sent.Set(&kept)
		c.After(sentWait, func() {
			if cp.sent.Peek() == &kept {
				cp.sent.Set(nil)
			}
		})
		cv.reload()
	})
}

// followSent forgets the message once the conversation has it.
func (cv *convo) followSent() {
	cp := cv.st.comp
	ui.Watch(func() bool { m := cp.sent.Get(); return m != nil && m.arrived(cv.d()) }, func(in, _ bool) {
		if in {
			cp.sent.Set(nil)
		}
	})
}

// sentBubble is the message on its way, under the conversation: faint while
// it goes; not sent, why, with Retry and Edit (back into the composer).
func (cv *convo) sentBubble() {
	k, cp := nui.Tok(), cv.st.comp
	ui.DynamicOn(cp.sent.Get, func(m *sentMsg) {
		if m == nil {
			return
		}
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Column().Style(s.Opacity(.6)).Children(func() { cv.userBubbleBody(&client.Item{Kind: "user", Text: m.text}) })
			if n := len(m.ats); n > 0 && m.text == "" {
				ui.Row().Style(s.Justify(s.End)).Children(func() { nui.Faint(nui.T("{0} attachments", n)) })
			}
			ui.Row().Style(s.Justify(s.End), s.Gap(6), s.Align(s.Center)).Children(func() {
				switch {
				case m.err == "" && m.resuming && !m.delivered:
					nui.Faint(nui.T("Starting the agent…"))
				case m.err == "":
					nui.Faint(nui.T("Sending…"))
				default:
					ui.Text(nui.T("Not sent: {0}", m.err)).Style(s.FontSize(nui.FSXs), s.TextColor(k.RedFG), s.Shrink(1), s.MinWidth(0))
					nui.Btn(nui.T("Retry"), "", nui.BtnGhost, nui.BtnXs).Style(s.NoShrink(true)).OnClick(func() { cv.deliver(*m) })
					nui.Btn(nui.T("Edit"), "", nui.BtnGhost, nui.BtnXs).Style(s.NoShrink(true)).Tooltip(nui.T("Put it back in the composer")).OnClick(func() {
						cp.put(m.text, m.ats, m.picked)
						cp.sent.Set(nil)
					})
				}
			})
		})
	})
}

// teamTarget is the teammate a draft starting with "@Name " is for, and
// the rest of it: such a message goes to that agent, not to this session.
// A mention further in is plain text.
func teamTarget(d *client.SessionDetail, text string) (client.Agent, string, bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "@") {
		return client.Agent{}, "", false
	}
	// A name can have spaces (the menu inserts it whole): the longest
	// name that the draft starts with, then a space, wins.
	var to client.Agent
	var rest string
	best := 0
	for _, a := range d.Team {
		if a.ID == d.Agent.ID || a.Role == client.RoleSubagent || a.TaskID != d.Agent.TaskID {
			continue
		}
		for _, name := range []string{a.Name, nui.RoleName(a)} {
			n := len(name)
			if n <= best || len(text) <= n+1 || !strings.EqualFold(text[1:1+n], name) {
				continue
			}
			if r, _ := utf8.DecodeRuneInString(text[1+n:]); unicode.IsSpace(r) {
				to, rest, best = a, strings.TrimSpace(text[1+n:]), n
			}
		}
	}
	return to, rest, best > 0
}

// mentionedPaths are the chosen files the draft still mentions.
func mentionedPaths(text string, picked []string) []string {
	var out []string
	words := strings.Fields(text)
	for _, p := range picked {
		for _, w := range words {
			if w == "@"+p {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// sendTeam sends a draft that starts with "@Name " to that teammate, as the
// board's composer does, and says so.
func (cv *convo) sendTeam(to client.Agent, body string) {
	cp := cv.st.comp
	files := cp.ats.Files()
	text, ats, picked := cp.text.Peek(), cp.ats.List.Peek(), cp.picked
	cp.clear()
	cp.sending.Set(true)
	task, name := cv.d().Agent.TaskID, nui.RoleName(to)
	cv.app.DoErr(func(ctx context.Context, src client.Source) error {
		t, err := teamOps(src)
		if err != nil {
			return err
		}
		return t.SendTeam(ctx, task, to.ID, body, files...)
	}, func(err error) {
		cp.sending.Set(false)
		if err != nil {
			if cp.empty() {
				cp.put(text, ats, picked)
			}
			return
		}
		cv.app.Toast(nui.T("Sent to {0}", name))
		cv.reload()
	})
}
