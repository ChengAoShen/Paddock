package session

import (
	"context"
	"maps"
	"slices"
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
	at := *it
	q := nui.T("Rewind to this message? Files go back too. The later part is kept as a branch.")
	ok := nui.T("Rewind to here")
	if edit {
		q = nui.T("Edit and resend this message? Files and conversation go back to before it. The undone part is kept as a branch.")
		ok = nui.T("Edit & resend")
		if len(it.Images)+len(it.Files) > 0 {
			q += " " + nui.T("Its attachments cannot be restored: attach them again.")
		}
	}
	cv.app.Confirm(nui.Question{Text: q, OK: ok, Safe: true, Do: func() { cv.takeBack(at, edit) }})
}

// takeBack goes back to before at. The page does it at once, not once the
// Hub has answered: the messages go and, with edit, at's text is there to
// change; nothing is sent until the files are back too. Refused, all is as
// it was.
func (cv *convo) takeBack(at client.Item, edit bool) {
	cp, undone := cv.st.comp, cv.st.undone
	all := cv.tl.Peek().all
	from := slices.IndexFunc(all, func(x client.Item) bool { return x.ID == at.ID })
	if from < 0 || cp.sending.Peek() {
		return // taken back already, or being so
	}
	before := undone.Peek()
	gone := maps.Clone(before)
	for _, x := range all[from:] {
		gone[x.ID] = true
	}
	typed := cp.text.Peek()
	cp.sending.Set(true)
	undone.Set(gone)
	if edit {
		cp.put(at.Text, nil, nil) // what was being typed is kept after it
	}
	put := cp.text.Peek()
	cv.app.DoErr(func(ctx context.Context, src client.Source) error {
		t, err := teamOps(src)
		if err != nil {
			return err
		}
		return t.RewindTo(ctx, cv.id, at)
	}, func(err error) {
		cp.sending.Set(false)
		if err != nil {
			undone.Set(before)
			if cp.text.Peek() == put {
				cp.text.Set(typed)
			}
		}
		cv.reload()
	})
}

// messageItems are a message's menu items. The ⋯ of its row of actions
// leaves out what the row has as buttons (bar): Copy, and Edit & resend.
func (cv *convo) messageItems(m *nui.Menu, it *client.Item, split, bar bool) {
	if !bar {
		m.Item(nui.T("Copy")).Icon("copy").OnClick(func() { copyText(cv.p, it.Text) })
	}
	if it.Kind == "agent" && touchInput(cv.p) { // a pointer selects in the text itself
		m.Item(nui.T("Select text")).Icon("doc").Tooltip(nui.T("Open the reply to select part of it")).OnClick(func() { openSelect(cv.p, it.Text) })
	}
	if !cv.full {
		return
	}
	if it.Kind == "user" {
		idle := !cv.d().Busy && !it.Time.IsZero() && !cv.st.comp.sending.Get()
		if !bar {
			m.Item(nui.T("Edit & resend")).Icon("edit").Disabled(!idle).Tooltip(nui.T("Put it back in the composer and go back to before it")).OnClick(func() { cv.rewindTo(it, true) })
		}
		m.Item(nui.T("Rewind to here")).Icon("undo").Disabled(!idle).Tooltip(nui.T("Undo this message and everything after it")).OnClick(func() { cv.rewindTo(it, false) })
	}
	cv.branchItems(m, it, split)
}

// branchItems start other conversations from an item: one that goes on
// from here, and with split one for each line of work in it.
func (cv *convo) branchItems(m *nui.Menu, it *client.Item, split bool) {
	if !it.Time.IsZero() {
		m.Item(nui.T("Fork from here")).Icon("fork").Tooltip(nui.T("A new conversation from this point")).OnClick(func() { cv.forkFrom(it) })
	}
	if split {
		m.Item(nui.T("Split into lines…")).Icon("split").Tooltip(nui.T("Give each line of work to a suitable agent")).
			OnClick(func() { cv.openSplit(client.SplitSelection{Items: []string{it.ID}}, "") })
	}
}

// msgBar is a message's row of actions (a desktop's; a phone has the long
// press), in the flow under the message, as the Claude app has it: quiet
// line icons with no panel — Copy, Edit & resend (the person's), and the ⋯
// with the rest, nothing twice — and how long ago it was. The person's is
// at the right, under their bubble. Its room is kept; it is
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
	if user && cv.full {
		off := func() bool { return cv.d().Busy || it.Get().Time.IsZero() || cv.st.comp.sending.Get() }
		msgBtn("edit", nui.T("Edit & resend")).Disabled(off).OnClick(func() { cv.rewindTo(it.Get(), true) })
	}
}
