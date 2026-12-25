package session

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// itemRow is an item, then what split off after it and the branches that
// fork there. A message shows its actions while the pointer is on it; a
// right-click opens them as a menu, with splitting from it. On a phone a
// long press selects its text, and Copy is under it.
func (cv *convo) itemRow(r row) {
	it := cv.item(r.id)
	first := ui.Untrack(it.Get)
	msg := ui.NewMemo(func() bool { return isMessage(it.Get()) })
	split := cv.full && cv.kind != kindSub && splittable(first)
	says := first.Kind == "user" || first.Kind == "agent"
	hot := ui.NewSignal(false)
	col := ui.Column().Style(s.Width(s.Fill), s.Gap(16), cv.foundLook(r.id, it))
	menu := cv.itemMenu(it, split)
	switch {
	case cv.p.Phone && says:
		// On a phone a long press selects text, as in most apps: the
		// message has no menu there (its Copy is under it, phoneCopy). Its
		// own selection: Select All in the system's menu takes this message,
		// not the whole conversation.
		col.Selectable()
	case !cv.p.Phone && (says || split):
		nui.ContextMenu(col, menu)
		col.OnHover(func(in bool) { hot.Set(in) })
	}
	col.Children(func() {
		switch {
		case says:
			// The actions are a row of the message's own, under it, kept
			// whether shown or not: they never lie over its text or the next
			// message's, and showing them moves nothing.
			ui.Column().Style(s.Gap(4)).Children(func() {
				cv.itemView(it)
				ui.Show(msg, func() {
					if cv.p.Phone {
						phoneCopy(cv.p, it)
					} else {
						cv.msgBar(it, hot, menu)
					}
				})
			})
		case r.imageDetail:
			card().Children(func() { cv.toolItem(it, rowHeight(cv.p, 36), true) })
		default:
			cv.itemView(it)
		}
		ui.For(func() []client.SecretaryAction { return cv.tl.Get().cards[r.id] }, func(a client.SecretaryAction) string { return a.ID }, cv.secretaryActionCard)
		cv.splitInline(r.id, false)
		cv.branchSwitch(r.id)
	})
}

// itemMenu is an item's menu: a message's actions and splitting from it.
func (cv *convo) itemMenu(it *ui.Memo[*client.Item], split bool) func(m *nui.Menu) {
	return func(m *nui.Menu) {
		cur := *it.Get()
		msg := isMessage(&cur)
		if text := cv.selectedText(); text != "" {
			m.Item(nui.T("Copy selected text")).Icon("copy").OnClick(func() { copyText(cv.p, text) })
			m.Separator()
		}
		if msg {
			cv.messageItems(m, &cur)
		}
		if !split {
			return
		}
		if msg {
			m.Separator()
		}
		m.Item(nui.T("Split into lines")).Icon("split").OnClick(func() { cv.openSplit(client.SplitSelection{Items: []string{cur.ID}}, "") })
		m.Item(nui.T("Split from here…")).OnClick(func() { cv.openSplit(client.SplitSelection{From: cur.ID}, cur.ID) })
		if !msg && !cur.Time.IsZero() {
			m.Item(nui.T("Fork from here")).Icon("fork").Tooltip(nui.T("A new conversation from this point")).OnClick(func() { cv.forkFrom(&cur) })
		}
	}
}

// itemView is one item of the conversation, by its kind (session.tsx
// ItemView). What grows as the agent works (a reply, a thought, a call, a
// sub-agent) follows its item in place; the rest is made anew as it
// changes.
func (cv *convo) itemView(it *ui.Memo[*client.Item]) {
	switch ui.Untrack(it.Get).Kind {
	case "agent":
		cv.reply(it)
	case "thought":
		cv.thought(it)
	case "tool":
		ui.Show(func() bool { return consultTool(it.Get()) }, func() { cv.consultLine(it) }, func() {
			ui.Show(func() bool { return it.Get().Tool != nil }, func() { card().Children(func() { cv.toolItem(it, rowHeight(cv.p, 36), false) }) })
		})
	case "subagent":
		ui.Show(func() bool { return it.Get().Sub != nil }, func() { cv.subAgent(it) })
	case "permission":
		cv.permission(it)
	default:
		ui.DynamicOn(it.Get, cv.still)
	}
}

// still is an item that does not change under the person's eyes.
func (cv *convo) still(it *client.Item) {
	k := nui.Tok()
	switch it.Kind {
	case "user":
		cv.userItem(it)
	case "review":
		if it.Review != nil && it.Review.ID != "" {
			cv.agentReviewCard(it) // reviewcard.go: another agent's
		} else if it.Review != nil {
			cv.reviewCard(it)
		}
	case "deliverable":
		cv.deliverable(it)
	case "checkpoint":
		quietLine("restore", it.Text+" · "+nui.Clock(it.Time), it.Detail)
	case "error":
		// An agent's protocol error in plain words; its own in the tooltip.
		text, raw := nui.PlainError(it.Text)
		kit.Fill(ui.Text(text).Style(s.FontSize(nui.FSSm), s.TextColor(k.RedFG), s.Padding(8, 12)), k.RedBG, nui.RTile).
			Style(s.BorderWidth(1), s.BorderColor(k.Red.Alpha(.4))).Tooltip(raw)
	default:
		n := it.Note
		switch {
		case n == nil:
			text, raw := nui.PlainError(it.Text)
			notice(k.OrangeFG, k.OrangeBG, "", text).Tooltip(raw)
		case advisorNoteKind(n):
			cv.advisorNote(it) // advisor.go
		case strings.HasPrefix(n.Kind, "prompt_"):
			cv.originCard(it) // items_notes.go: a message from elsewhere, folded
		case n.Kind == "compat":
			cv.compatLine(it) // items_notes.go: with Retry
		default:
			noteLine(it)
		}
	}
}

// splittable: messages and steps of work can be split from; the "older"
// notice and checkpoints can't.
func splittable(it *client.Item) bool {
	return it.ID != client.OlderItemID && it.Kind != "checkpoint"
}
