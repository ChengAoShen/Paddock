package session

import (
	"maps"
	"reflect"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit/approvals"
)

// mdListIndent is the room of a list's markers, in ems: the library
// measures a number without the tabular figures it draws it with, and at
// its own 1.6 the point of "44." fell to a line of its own.
const mdListIndent = 2.2

var toolIcon = map[string]string{"edit": "code", "execute": "terminal", "read": "doc", "fetch": "globe", "search": "search",
	"think": "brain", "delete": "trash", "move": "arrow.right"}

// kindIcon is a deliverable's icon by its kind.
var kindIcon = map[string]string{"image": "image", "pdf": "doc", "markdown": "doc", "code": "code", "diff": "code", "html": "globe"}

// thoughtHead is a thought's folded line: "Thinking", with how long it
// took once that is a second or more (Codex sends its summary at once:
// "Thinking · 0s" said nothing).
func thoughtHead(seconds float64) string {
	if seconds < 1 {
		return nui.T("Thinking")
	}
	return nui.T("Thinking") + " · " + nui.DurationText(seconds)
}

func iconOr(m map[string]string, key, def string) string {
	if v, ok := m[key]; ok {
		return v
	}
	return def
}

// userItem is what the person, or Paddock in their place, told the agent.
func (cv *convo) userItem(it *client.Item) {
	k := nui.Tok()
	if it.Resumed {
		// Paddock's "continue" once the allowance is back: a quiet line in
		// the page's words, the prompt in its tooltip.
		quietLine("clock", nui.T("Allowance is back; carrying on with the work"), it.Text)
		return
	}
	if it.Goal {
		// Sent by the goal, not typed: a quiet line, the prompt in its
		// tooltip.
		text := it.Text
		if obj, _ := client.GoalReply(text); obj != "" {
			text = strings.TrimPrefix(obj, "/goal ") // the objective, not Paddock's note
		}
		quietLine("pin", nui.T("Goal")+" · "+nui.MidTrunc(strings.Join(strings.Fields(text), " "), 80), it.Text)
		return
	}
	if n, ok := client.ReadPaddockNote(it.Text); ok && len(it.Images) == 0 {
		cv.paddockNote(it, n)
		return
	}
	if brief, task, ok := teamBrief(it.Text); ok {
		// What Paddock put before the task (who the agent is on the team, the
		// tools it has) is folded away: the message is the task.
		ui.Column().Style(s.Gap(6)).Children(func() {
			cv.fold(it.ID+"\x00brief", true, foldHead("people", nui.T("Paddock's team instructions")), func() {
				ui.Text(brief).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
			})
			if task != "" || len(it.Images) > 0 || len(it.Files) > 0 {
				own := *it
				own.Text = task
				cv.userBubble(&own)
			}
		})
		return
	}
	cv.userBubble(it)
}

// paddockNote is a message Paddock itself gave the agent, folded.
func (cv *convo) paddockNote(it *client.Item, n client.PaddockNote) {
	k := nui.Tok()
	// The marks before 0.0.7 keep their own labels; the five of now are
	// labelled by kind.
	label := nui.T("Paddock told the agent")
	if l, ok := sysLabel[n.Mark]; ok {
		label = nui.T(l)
	}
	if l := noteFrom(n); l != "" {
		label = l // a review sent back, a rule's message: whose
	}
	icon := n.Mark
	var msgs []busMsg
	if n.Messages {
		icon = "team bus"
		msgs = busMessages(n.Body)
		if fromPerson(msgs) {
			// The person's own message to this agent: theirs, as they wrote
			// it, marked as come through the team.
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text(nui.T("From you, through the team")).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3))
				own := *it
				var texts []string
				for _, x := range msgs {
					texts = append(texts, x.text)
				}
				own.Text = strings.Join(texts, "\n\n")
				cv.userBubble(&own)
			})
			return
		}
		label = busLabel(msgs)
	}
	cv.fold(it.ID, true, foldHead(iconOr(sysIcon, icon, "suggest"), label), func() {
		if len(msgs) == 0 {
			ui.Text(n.Body).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
			return
		}
		// Each message under its sender, without what Paddock tells the
		// agent about answering (the reply hints).
		ui.Column().Style(s.Gap(8)).Children(func() {
			for _, m := range msgs {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text(busLabel([]busMsg{m})).Style(s.FontSize(nui.FSXs), s.FontWeight(600), s.TextColor(k.Text2))
					ui.Text(m.text).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
				})
			}
		})
	})
}

// reply is what the agent wrote. It streams in (pace and fade) only once it
// grows while shown: opening a busy conversation shows what came so far at
// once.
func (cv *convo) reply(it *ui.Memo[*client.Item]) {
	// A goal's echo and verdict are Paddock's machinery: the goal's prompt
	// above is its quiet line already (one per round), the verdict is the
	// goal strip's state.
	text := ui.NewMemo(func() string {
		_, reply := client.GoalReply(it.Get().Text)
		if strings.TrimSpace(reply) == "" {
			return ""
		}
		return linkLocalImages(reply)
	})
	id, had := ui.Untrack(it.Get).ID, len(ui.Untrack(text.Get))
	done := func() bool { return cv.tl.Get().writing != id || len(text.Get()) <= had }
	images := readItem(it, func(it *client.Item) []string { return imageRefs(nil, it.Images) })
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Show(func() bool { return text.Get() != "" }, func() { markdown.Stream(text, done, cv.st.md) })
		// The images the agent shows, under what it says.
		cv.thumbs(id, images)
	})
}

// readItem makes a memo of a list an item's part shows.
func readItem[T any](it *ui.Memo[*client.Item], fn func(it *client.Item) T) *ui.Memo[T] {
	return ui.NewMemoFunc(func() T { return fn(it.Get()) }, func(a, b T) bool { return reflect.DeepEqual(a, b) })
}

// thought is a thought, folded.
func (cv *convo) thought(it *ui.Memo[*client.Item]) {
	cv.fold(ui.Untrack(it.Get).ID, true, foldHead("brain", func() string { return thoughtHead(it.Get().Duration) }), func() {
		markdown.View(func() string { return it.Get().Text }, cv.st.mdSoft)
	})
}

// permission is an approval in the conversation: its card while it waits
// for the person, who handles it while an agent does, a line once answered
// with no call of its own to mark (approvalmarks.go).
func (cv *convo) permission(it *ui.Memo[*client.Item]) {
	k := nui.Tok()
	type waits struct {
		ap     *client.Approval
		routed bool
	}
	who := nui.PickList(cv.p, func(w *client.Workspace) waits {
		id := it.Get().Approval
		if id == "" || w == nil {
			return waits{}
		}
		for _, ap := range w.Approvals {
			if ap.ID == id {
				return waits{&ap, false}
			}
		}
		// Waiting on the agent that delegated the work: who handles it, and
		// Allow / Deny to step in (not "Answered").
		for _, ap := range w.Routed {
			if ap.ID == id && !approvals.Leaving(cv.app, ap.ID) {
				return waits{&ap, true}
			}
		}
		return waits{}
	})
	ui.DynamicOnFunc(who.Get, func(w waits) {
		if w.ap != nil {
			ui.Column().Children(func() {
				if !w.routed && cv.p.Phone {
					// Answered over the composer, or on the sheet of the rest
					// (phoneDock): not twice on the page.
					ui.Show(func() bool { return cv.pinned.Get() != w.ap.ID }, func() { quietLine("checkmark.shield", nui.T("Waits for you · {0}", w.ap.Title), "") })
					return
				}
				if w.routed {
					approvals.HandledItem(cv.p, *w.ap, cv.p.Phone)
				} else {
					approvals.Item(cv.p, *w.ap)
				}
				// In view is Allow and Deny in view, at its foot.
				cv.cardInView(ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Bottom(28), s.Width(1), s.Height(1)), w.ap.ID)
			})
			return
		}
		it := ui.Untrack(it.Get)
		if it.Approval == "" {
			quietLine("checkmark.shield", answeredLine(it), it.Text)
			return
		}
		nui.Card().Style(s.Padding(10, 12), s.BorderColor(k.Orange.Alpha(.55))).Children(func() {
			ui.Row().Style(s.Gap(8)).Children(func() {
				nui.Icon("checkmark.shield", 14).Style(s.TextColor(k.Text2))
				ui.Text(it.Text).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.Grow(1), s.Shrink(1))
				ui.Text(nui.T("Answered")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3))
			})
		})
	}, func(a, b waits) bool { return reflect.DeepEqual(a, b) })
}

// cardInView notes whether approval id's card is in view, by at: the line
// over the composer does not say what the person sees (dock.go).
func (cv *convo) cardInView(at ui.Element, id string) {
	set := func(on bool) {
		if cv.cards.Peek()[id] == on {
			return
		}
		m := maps.Clone(cv.cards.Peek())
		if on {
			m[id] = true
		} else {
			delete(m, id)
		}
		cv.cards.Set(m)
	}
	in := at.InView(ui.InViewOptions{})
	ui.Watch(in.Get, func(on, _ bool) { set(on) })
	ui.OnCleanup(func() { set(false) })
}
