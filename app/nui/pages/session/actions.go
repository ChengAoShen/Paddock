package session

import (
	"context"
	"strings"
	"time"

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
func copyText(c *ui.Context, p *nui.Page, text string) {
	c.Services().WriteClipboard(text)
	p.App.Toast(nui.T("Copied"))
}

// forkFrom branches the conversation as it was at a message, in a worktree
// of its own, and opens it.
func forkFrom(p *nui.Page, d *client.SessionDetail, it *client.Item) {
	at := it.Time
	goTo(p, func(ctx context.Context, s client.Source) (string, error) {
		t, err := teamOps(s)
		if err != nil {
			return "", err
		}
		return t.Fork(ctx, d.Agent.ID, client.ForkInput{At: at})
	})
}

// rewindTo asks, then goes back to before the person's message: the files
// and the conversation together (agentd's rewind restores the checkpoint
// and moves the conversation's head; there is no way to take back only one
// of them). With edit, the message's text goes into the composer, to be
// changed and sent again.
func rewindTo(p *nui.Page, st *state, d *client.SessionDetail, it *client.Item, edit bool) {
	id, item, at, text := d.Agent.ID, it.ID, it.Time, it.Text
	lost := len(it.Images)+len(it.Files) > 0
	q := nui.T("Rewind to this message? Files go back too. The later part is kept as a branch.")
	ok := nui.T("Rewind to here")
	if edit {
		q = nui.T("Edit and resend this message? Files and conversation go back to before it. The undone part is kept as a branch.")
		ok = nui.T("Edit & resend")
		if lost {
			q += " " + nui.T("Its attachments cannot be restored: attach them again.")
		}
	}
	ask(st, q, ok, func() {
		p.App.Do(func(ctx context.Context, s client.Source) error {
			t, err := teamOps(s)
			if err != nil {
				return err
			}
			return t.RewindTo(ctx, id, item, at)
		}, func() {
			if edit {
				cp := &st.comp
				if strings.TrimSpace(cp.text) != "" {
					text += "\n\n" + cp.text // what was being typed is kept after it
				}
				cp.text, cp.dismissed = text, ""
			}
			p.App.Reload("session:" + id)
		})
	})
}

// messageItems are a message's menu items: the hover bar's actions, and
// what a right click or a long press on a phone shows.
func messageItems(m *ui.Menu, c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, it *client.Item, full bool) {
	if m.Item(nui.T("Copy")).Chosen() {
		copyText(c, p, it.Text)
	}
	if it.Kind == "agent" && m.Item(nui.T("Select text")).Tooltip(nui.T("Open the reply to select part of it")).Chosen() {
		openSelect(st, it.Text)
	}
	if !full {
		return
	}
	idle := !d.Busy && !it.Time.IsZero()
	if it.Kind == "user" {
		if m.Item(nui.T("Edit & resend")).Disabled(!idle).Tooltip(nui.T("Put it back in the composer and go back to before it")).Chosen() {
			rewindTo(p, st, d, it, true)
		}
		if m.Item(nui.T("Rewind to here")).Disabled(!idle).Tooltip(nui.T("Undo this message and everything after it")).Chosen() {
			rewindTo(p, st, d, it, false)
		}
	}
	if m.Item(nui.T("Fork from here")).Disabled(it.Time.IsZero()).
		Tooltip(nui.T("A new conversation from this point")).Chosen() {
		forkFrom(p, d, it)
	}
}

// phoneCopy is a message's one action on a phone, under it: Copy, the
// whole message (a long press selects part of it).
func phoneCopy(c *ui.Context, p *nui.Page, it *client.Item) {
	if strings.TrimSpace(it.Text) == "" || it.Time.IsZero() {
		return
	}
	k := nui.Tok(c)
	row := ui.Row(c).Height(barH).Margin(0, -5)
	if it.Kind == "user" {
		row.Justify(ui.End)
	}
	row.Children(func() {
		b := ui.ButtonBase(c).Size(32, 28).Radius(6).Center().TextColor(k.Text3).Label(nui.T("Copy message"))
		b.Children(func() { nui.Icon(c, "content_copy", 14) })
		if b.Clicked() {
			copyText(c, p, it.Text)
		}
	})
}

// barH is the height of a message's line of actions.
const barH = 28

// msgBar is a message's row of actions (a desktop's; a phone has the long
// press), in the flow under the message, as the Claude app has it: quiet
// line icons with no panel — Copy, by kind Edit & resend and Rewind (the
// person's) or Split out, Fork, the menu — and how long ago it was. The
// person's is at the right, under their bubble.
func msgBar(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, it *client.Item, full bool, menu func(*ui.Menu)) {
	k := nui.Tok(c)
	clock := func() {
		if !it.Time.IsZero() {
			ui.Text(c, nui.AgoText(it.Time)).FontSize(nui.FSXs).TextColor(k.Text3).Padding(0, 6).SingleLine().Tooltip(stamp(it.Time))
		}
	}
	ui.Row(c).Height(barH).Gap(6).AlignItems(ui.Center).Children(func() {
		user := it.Kind == "user"
		if user {
			clock()
		}
		btn := func(icon, label string, off bool) ui.Element {
			b := ui.ButtonBase(c).Size(26, 26).Radius(6).Center().TextColor(k.Text3).Label(label).Tooltip(label).Disabled(off)
			if off {
				b.Opacity(.4)
			} else if b.Hovered() {
				b.Background(k.Hover).TextColor(k.Text)
			}
			return b.Children(func() { nui.Icon(c, icon, 13) })
		}
		if btn("content_copy", nui.T("Copy message"), false).Clicked() {
			copyText(c, p, it.Text)
		}
		if full {
			idle := !d.Busy && !it.Time.IsZero()
			if it.Kind == "user" {
				if btn("edit", nui.T("Edit & resend"), !idle).Clicked() && idle {
					rewindTo(p, st, d, it, true)
				}
				if btn("undo", nui.T("Rewind to here"), !idle).Clicked() && idle {
					rewindTo(p, st, d, it, false)
				}
			} else if splittable(it) && btn("arrow_split", nui.T("Split into lines"), false).Clicked() {
				openSplit(st, client.SplitSelection{Items: []string{it.ID}}, "")
			}
			if btn("fork", nui.T("Fork from here"), it.Time.IsZero()).Clicked() && !it.Time.IsZero() {
				forkFrom(p, d, it)
			}
		}
		open := st.menuOpen && st.menuItem == it.ID
		at, self := ui.AnchorBottomStart, ui.AnchorTopStart
		if user {
			at, self = ui.AnchorBottomEnd, ui.AnchorTopEnd
		}
		btn("more", nui.T("More"), false).PopoverMenuButton(menu, nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: at, Self: self, Open: &open}))
		if open {
			st.menuOpen, st.menuItem = true, it.ID
		} else if st.menuItem == it.ID {
			st.menuOpen, st.menuItem = false, ""
		}
		if !user {
			clock()
		}
	})
}
