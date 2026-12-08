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
		return it.Text != ""
	case "user":
		return !(sysRe.MatchString(it.Text) && len(it.Images) == 0)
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
	q := nui.T("Rewind to before this message? Files go back to before its turn and the conversation to the message before it; the undone branch is kept.")
	ok := nui.T("Rewind code and conversation")
	if edit {
		q = nui.T("Edit this message and send it again? Files go back to before its turn and the conversation to the message before it; the undone branch is kept, and its text goes into the composer.")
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
	if !full {
		return
	}
	idle := !d.Busy && !it.Time.IsZero()
	if it.Kind == "user" {
		if m.Item(nui.T("Edit & resend")).Disabled(!idle).Tooltip(nui.T("Put it back in the composer, from before it")).Chosen() {
			rewindTo(p, st, d, it, true)
		}
		if m.Item(nui.T("Rewind code and conversation")).Disabled(!idle).Tooltip(nui.T("Files and conversation go back to before this message")).Chosen() {
			rewindTo(p, st, d, it, false)
		}
	}
	if m.Item(nui.T("Fork from here")).Disabled(it.Time.IsZero()).
		Tooltip(nui.T("A copy of the conversation as it was at this message, in its own worktree")).Chosen() {
		forkFrom(p, d, it)
	}
}

// msgBar is the capsule over a message's top right edge while the pointer
// is on it (a desktop's; a phone has the long press): its time, Copy, and
// by kind Edit & resend, Rewind and Fork, and the menu.
func msgBar(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, it *client.Item, full bool, menu func(*ui.Menu)) {
	k := nui.Tok(c)
	nui.Glass(c, ui.Row(c).Absolute().Right(0).Top(-8).Height(28).Padding(0, 2).Gap(1).Radius(nui.RBtn).AlignItems(ui.Center)).
		Background(k.GlassBG.Over(k.WindowTint)).ZIndex(3).Children(func() {
		if !it.Time.IsZero() {
			ui.Text(c, nui.Clock(it.Time)).FontSize(nui.FSXs).TextColor(k.Text3).Padding(0, 6).SingleLine().Tooltip(stamp(it.Time))
		}
		if nui.Btn(c, nui.T("Copy"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
			copyText(c, p, it.Text)
		}
		btn := func(icon, label string, off bool) ui.Element {
			b := ui.ButtonBase(c).Size(24, 24).Radius(6).Center().TextColor(k.Text2).Label(label).Tooltip(label).Disabled(off)
			if off {
				b.Opacity(.4)
			} else if b.Hovered() {
				b.Background(k.Hover).TextColor(k.Text)
			}
			return b.Children(func() { nui.Icon(c, icon, 13) })
		}
		if full {
			idle := !d.Busy && !it.Time.IsZero()
			if it.Kind == "user" {
				if btn("edit", nui.T("Edit & resend"), !idle).Clicked() && idle {
					rewindTo(p, st, d, it, true)
				}
				if btn("undo", nui.T("Rewind code and conversation"), !idle).Clicked() && idle {
					rewindTo(p, st, d, it, false)
				}
			}
			if btn("fork", nui.T("Fork from here"), it.Time.IsZero()).Clicked() && !it.Time.IsZero() {
				forkFrom(p, d, it)
			}
		}
		open := st.menuOpen && st.menuItem == it.ID
		btn("more", nui.T("More"), false).PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Open: &open})
		if open {
			st.menuOpen, st.menuItem = true, it.ID
		} else if st.menuItem == it.ID {
			st.menuOpen, st.menuItem = false, ""
		}
	})
}

// msgAnchor is where a phone's long press opens a message's menu: nothing
// to see, over the message's top right.
func msgAnchor(c *ui.Context, st *state, menu func(*ui.Menu)) {
	open := true
	ui.ButtonBase(c).Absolute().Right(0).Top(0).Size(28, 28).
		PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Open: &open})
	if !open {
		st.menuOpen, st.menuItem = false, ""
	}
}
