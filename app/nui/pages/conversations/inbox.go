package conversations

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Inbox at the top of the page: the sessions that need the person
// (an approval or a question waits, an agent stopped with an error or
// wrote to them, a turn finished since they last opened the session),
// derived from the workspace (client.Inbox). Each row opens its session,
// and can be marked as read or snoozed until its session has new
// activity; a new event of the session brings it back.

// inboxShown is how many rows show before "Show all".
const inboxShown = 5

// reasonText says why a session is in the inbox.
func reasonText(i client.InboxItem) string {
	switch i.Reason {
	case client.InboxApproval:
		if i.Count > 1 {
			return nui.T("Waiting for {0} approvals", i.Count)
		}
		return nui.T("Waiting for your approval")
	case client.InboxQuestion:
		return nui.T("Asked you a question")
	case client.InboxError:
		return nui.T("Stopped with an error")
	case client.InboxMessage:
		return nui.T("Messaged you")
	}
	return nui.T("Finished, unread")
}

func reasonTone(i client.InboxItem) nui.Tone {
	switch {
	case i.Urgent():
		return nui.ToneWarn
	case i.Reason == client.InboxError:
		return nui.ToneError
	case i.Reason == client.InboxMessage:
		return nui.ToneAccent
	}
	return nui.ToneGray
}

func inbox(c *ui.Context, p *nui.Page) {
	items := p.App.Inbox()
	if len(items) == 0 {
		return
	}
	k := nui.Tok(c)
	shown := items
	// A phone shows three: the list of conversations stays in sight under them.
	most := inboxShown
	if p.Phone {
		most = 3
	}
	if !pageStateOf(p.App).inboxAll && len(shown) > most {
		shown = shown[:most]
	}
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 4).Children(func() {
			nui.SectLabel(c, nui.T("Inbox"))
			nui.Badge(c, len(items), 16)
			ui.Spacer(c)
			if len(items) > most {
				label := nui.T("Show all")
				if pageStateOf(p.App).inboxAll {
					label = nui.T("Show fewer")
				}
				if nui.Btn(c, label, "", nui.BtnGhost, nui.BtnXs).Clicked() {
					pageStateOf(p.App).inboxAll = !pageStateOf(p.App).inboxAll
				}
			}
		})
		card := nui.Card(c).Label(nui.T("Inbox"))
		if p.Phone {
			card.Children(func() {
				for _, it := range shown {
					phoneInboxRow(c, p, it)
				}
			})
			return
		}
		card.Background(k.FrostBG).Padding(4).Children(func() {
			for _, it := range shown {
				desktopInboxRow(c, p, it)
			}
		})
	})
}

// inboxMenu gives an inbox row the menu of its conversation (App.NodeMenu,
// the one the list's rows and their menu button have), opened by a right-click.
func inboxMenu(c *ui.Context, p *nui.Page, open ui.Element, it client.InboxItem) {
	w := p.App.Workspace()
	if w == nil {
		return
	}
	for _, a := range w.Agents {
		if a.ID == it.SessionID {
			open.PopoverMenu(p.App.NodeMenu(nui.NodeOfAgent(w, a)), nui.ContextLook(c))
			return
		}
	}
}

func inboxKey(c *ui.Context, it client.InboxItem) *ui.Context {
	return c.Key("inbox:" + it.SessionID)
}

func desktopInboxRow(c *ui.Context, p *nui.Page, it client.InboxItem) {
	k := nui.Tok(c)
	c = inboxKey(c, it)
	// The whole row is shaded under the pointer, its two actions included:
	// shading the open button alone left them outside the highlight.
	row := ui.Row(c).Height(48).Padding(0, 6, 0, 10).Gap(10).Radius(nui.RTile)
	if row.Hovered() {
		row.Background(k.Hover)
	}
	row.Children(func() {
		open := ui.ButtonBase(c.Key("open")).Grow(1).MinWidth(0).Height(44).Gap(12).Radius(nui.RTile).Justify(ui.Start).Label(nui.T("Open") + " " + it.Title)
		inboxMenu(c, p, open, it)
		open.Children(func() {
			nui.Mark(c, it.Icon, it.Program, 28)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(8).MinWidth(0).Children(func() {
					ui.Text(c, it.Title).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1)
					nui.Pill(c, reasonText(it), reasonTone(it))
				})
				sub := it.Name
				if it.Detail != "" {
					sub += detailSep(it) + it.Detail
				}
				ui.Text(c, sub).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
			})
			ui.Text(c, nui.AgoText(it.Time)).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Shrink(0)
		})
		if open.Clicked() && !nui.Beside(p.App, open, it.SessionID) {
			p.Go("/session/" + it.SessionID)
		}
		if nui.IconBtn(c.Key("read"), "check", nui.T("Mark as read"), 13).Clicked() {
			p.App.InboxRead(it)
		}
		if nui.IconBtn(c.Key("snooze"), "clock", nui.T("Snooze until something new happens"), 13).Clicked() {
			p.App.InboxSnooze(it)
		}
	})
}

// phoneInboxRow is a row at least 44 high: the row opens the session, and
// its two actions are icons at its end, each 44 across (no swipes).
func phoneInboxRow(c *ui.Context, p *nui.Page, it client.InboxItem) {
	k := nui.Tok(c)
	c = inboxKey(c, it)
	ui.Row(c).AlignItems(ui.Center).PaddingRight(6).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
		open := ui.ButtonBase(c.Key("open")).MinHeight(60).Padding(10, 6, 10, 14).Gap(12).Grow(1).MinWidth(0).Justify(ui.Start).AlignItems(ui.Start).Label(nui.T("Open") + " " + it.Title)
		inboxMenu(c, p, open, it)
		open.Children(func() {
			nui.Mark(c, it.Icon, it.Program, 30)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, it.Title).FontSize(15).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).Shrink(1)
					nui.Faint(c, nui.Ago(it.Time)).Shrink(0)
				})
				ui.Row(c).Gap(6).Children(func() { nui.Pill(c, reasonText(it), reasonTone(it)) })
				if it.Detail != "" {
					ui.Text(c, it.Name+detailSep(it)+it.Detail).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
				}
			})
		})
		if open.Clicked() && !nui.Beside(p.App, open, it.SessionID) {
			p.Go("/session/" + it.SessionID)
		}
		if nui.IconBtn(c.Key("read"), "check", nui.T("Mark as read"), 18).Size(44, 44).Clicked() {
			p.App.InboxRead(it)
		}
		if nui.IconBtn(c.Key("snooze"), "clock", nui.T("Snooze until something new happens"), 18).Size(44, 44).Clicked() {
			p.App.InboxSnooze(it)
		}
	})
}

// detailSep goes between the agent's name and the detail: a space before a
// report ("主控 汇报：已完成 · …"), a dot otherwise.
func detailSep(it client.InboxItem) string {
	if it.Reason == client.InboxMessage && client.IsReportPreview(it.Detail) {
		return " "
	}
	return " · "
}
