package session

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// isMessage tells the person's messages and the agent's replies, the items
// that have actions (copy, edit, rewind, fork), from the steps of work and
// Paddock's own notes.
func isMessage(it *client.Item) bool {
	switch it.Kind {
	case "agent":
		_, reply := client.GoalReply(it.Text)
		return strings.TrimSpace(reply) != ""
	case "user":
		return !it.Goal && !it.Resumed && !(sysRe.MatchString(it.Text) && len(it.Images) == 0)
	}
	return false
}

// stamp is a time in full, for a tooltip.
func stamp(t time.Time) string {
	return t.Local().Format("2006-01-02 15:04:05")
}

// copyText puts text on the clipboard and says so.
func copyText(p *nui.Page, text string) {
	ui.Current().WriteClipboard(text)
	p.App.Toast(nui.T("Copied"))
}

// phoneCopy is a message's one action on a phone, under it: Copy, the whole
// message (a long press selects part of it).
func phoneCopy(p *nui.Page, it *ui.Memo[*client.Item]) {
	k := nui.Tok()
	first := ui.Untrack(it.Get)
	ui.Show(func() bool { return strings.TrimSpace(it.Get().Text) != "" && !it.Get().Time.IsZero() }, func() {
		ui.Row().Style(s.Height(barH), s.Margin(0, -5), s.When(first.Kind == "user", s.Justify(s.End))).Children(func() {
			ui.ButtonBase().Style(s.Width(nui.PhoneTap), s.Height(nui.PhoneTap), s.Margin(-8, -14), s.Align(s.Center), s.Justify(s.Center), s.TextColor(k.Text3)).Label(nui.T("Copy message")).
				Children(func() { nui.Icon("content_copy", 14) }).OnClick(func() { copyText(p, it.Get().Text) })
		})
	})
}

// barH is the height of a message's line of actions.
const barH = 28

// selectedText is the text selected in the conversation.
func (cv *convo) selectedText() string {
	return strings.TrimSpace(strings.Join(cv.selected(), "\n"))
}

// selected are the parts of the conversation selected, a paragraph each.
func (cv *convo) selected() []string {
	if cv.list == nil {
		return nil
	}
	var parts []string
	for _, x := range cv.list.SelectedTexts() {
		rs := []rune(x.Text)
		if x.Start >= 0 && x.End <= len(rs) && x.Start < x.End {
			parts = append(parts, string(rs[x.Start:x.End]))
		}
	}
	return parts
}

// selection is what the split panel starts from: the selection, else the
// whole conversation.
func (cv *convo) selection() client.SplitSelection {
	t := cv.selectedText()
	if t == "" {
		return client.SplitSelection{}
	}
	return client.SplitSelection{Text: string([]rune(t)[:min(len([]rune(t)), 4000)]), Items: itemsOf(cv.tl.Peek().all, cv.selected())}
}

// itemsOf are the items whose text holds one of the selected parts.
func itemsOf(items []client.Item, parts []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		for _, it := range items {
			if !seen[it.ID] && it.Text != "" && strings.Contains(it.Text, part) {
				seen[it.ID] = true
				out = append(out, it.ID)
				break
			}
		}
	}
	return out
}

// forkFrom branches the conversation as it was at a message, in a worktree
// of its own, and opens it.
func (cv *convo) forkFrom(it *client.Item) {
	at := it.Time
	goTo(cv.p, func(ctx context.Context, src client.Source) (string, error) {
		t, err := teamOps(src)
		if err != nil {
			return "", err
		}
		return t.Fork(ctx, cv.id, client.ForkInput{At: at})
	})
}

// rewindTo asks, then goes back to before the person's message: the files
// and the conversation together (agentd's rewind restores the checkpoint
// and moves the conversation's head; there is no way to take back only one
// of them). With edit, the message's text goes into the composer, to be
// changed and sent again.
func (cv *convo) rewindTo(it *client.Item, edit bool) {
	item, at, text := it.ID, it.Time, it.Text
	q := nui.T("Rewind to this message? Files go back too. The later part is kept as a branch.")
	ok := nui.T("Rewind to here")
	if edit {
		q = nui.T("Edit and resend this message? Files and conversation go back to before it. The undone part is kept as a branch.")
		ok = nui.T("Edit & resend")
		if len(it.Images)+len(it.Files) > 0 {
			q += " " + nui.T("Its attachments cannot be restored: attach them again.")
		}
	}
	cv.app.Confirm(nui.Question{Text: q, OK: ok, Safe: true, Do: func() {
		cv.app.Do(func(ctx context.Context, src client.Source) error {
			t, err := teamOps(src)
			if err != nil {
				return err
			}
			return t.RewindTo(ctx, cv.id, item, at)
		}, func() {
			if edit {
				cv.st.comp.put(text, nil, nil) // what was being typed is kept after it
			}
			cv.reload()
		})
	}})
}

// messageItems are a message's menu items: the hover bar's actions, and
// what a right click shows.
func (cv *convo) messageItems(m *nui.Menu, it *client.Item) {
	m.Item(nui.T("Copy")).Icon("copy").OnClick(func() { copyText(cv.p, it.Text) })
	if it.Kind == "agent" {
		m.Item(nui.T("Select text")).Tooltip(nui.T("Open the reply to select part of it")).OnClick(func() { openSelect(cv.p, it.Text) })
	}
	if !cv.full {
		return
	}
	idle := !cv.d().Busy && !it.Time.IsZero()
	if it.Kind == "user" {
		m.Item(nui.T("Edit & resend")).Icon("edit").Disabled(!idle).Tooltip(nui.T("Put it back in the composer and go back to before it")).OnClick(func() { cv.rewindTo(it, true) })
		m.Item(nui.T("Rewind to here")).Icon("undo").Disabled(!idle).Tooltip(nui.T("Undo this message and everything after it")).OnClick(func() { cv.rewindTo(it, false) })
	}
	m.Item(nui.T("Fork from here")).Icon("fork").Disabled(it.Time.IsZero()).Tooltip(nui.T("A new conversation from this point")).OnClick(func() { cv.forkFrom(it) })
}

// msgBar is a message's row of actions (a desktop's; a phone has the long
// press), in the flow under the message, as the Claude app has it: quiet
// line icons with no panel — Copy, by kind Edit & resend and Rewind (the
// person's) or Split out, Fork, the menu — and how long ago it was. The
// person's is at the right, under their bubble. Its room is kept; it is
// made while the pointer is on the message, its menu is open, or the
// message is the latest reply.
func (cv *convo) msgBar(it *ui.Memo[*client.Item], hot *ui.Signal[bool], menu func(m *nui.Menu)) {
	first := ui.Untrack(it.Get)
	user, id := first.Kind == "user", first.ID
	open := ui.NewSignal(false)
	row := ui.Row().Style(s.Height(barH), s.Margin(0, -5))
	if user {
		row.Style(s.Justify(s.End))
	}
	row.Children(func() {
		ui.Show(func() bool { return hot.Get() || open.Get() || cv.tl.Get().latest == id }, func() {
			ui.Row().Style(s.Height(barH), s.Gap(6), s.Align(s.Center), s.Enter(s.Opacity(0)), barFade).Children(func() {
				if user {
					cv.msgTime(it)
				}
				cv.msgButtons(it, user)
				look := nui.MenuOpts{Open: open}
				if user {
					look.Placement.Align = s.End
				}
				nui.MenuButton(msgBtn("more", nui.T("More")), menu, look)
				if !user {
					cv.msgTime(it)
				}
			})
		})
	})
}

var barFade = ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}})

func (cv *convo) msgTime(it *ui.Memo[*client.Item]) {
	ui.DynamicOn(func() time.Time { return it.Get().Time }, func(at time.Time) {
		if !at.IsZero() {
			ui.Text(cv.p.AgoText(at)).Style(s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3), s.Padding(0, 6), s.SingleLine(true)).Tooltip(stamp(at))
		}
	})
}

// msgBtn is a button of the bar.
func msgBtn(icon, label string) ui.Element {
	k := nui.Tok()
	return ui.ButtonBase().Style(s.Width(26), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.TextColor(k.Text3),
		s.Hover(s.Background(k.Hover), s.TextColor(k.Text))).Label(label).Tooltip(label).Children(func() { nui.Icon(icon, 13) })
}

func (cv *convo) msgButtons(it *ui.Memo[*client.Item], user bool) {
	msgBtn("content_copy", nui.T("Copy message")).OnClick(func() { copyText(cv.p, it.Get().Text) })
	if !cv.full {
		return
	}
	dated := func() bool { return !it.Get().Time.IsZero() }
	busy := func() bool { return cv.d().Busy || !dated() }
	if user {
		msgBtn("edit", nui.T("Edit & resend")).Disabled(busy).OnClick(func() { cv.rewindTo(it.Get(), true) })
		msgBtn("undo", nui.T("Rewind to here")).Disabled(busy).OnClick(func() { cv.rewindTo(it.Get(), false) })
	} else if cv.kind != kindSub && splittable(ui.Untrack(it.Get)) {
		msgBtn("arrow_split", nui.T("Split into lines")).OnClick(func() { cv.openSplit(client.SplitSelection{Items: []string{it.Get().ID}}, "") })
	}
	msgBtn("fork", nui.T("Fork from here")).Disabled(func() bool { return !dated() }).OnClick(func() { cv.forkFrom(it.Get()) })
}
