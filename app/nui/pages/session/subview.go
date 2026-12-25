package session

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// A sub-agent its program opened inside a conversation (Claude Code's
// Task/Agent tool, Codex's spawned agents) has its own conversation, which
// the Hub serves from what the program keeps of it (agentd
// subagent_events.go) under the sub-agent's id, "<parent>:<tool call>".
// It opens as any conversation does (the sidebar's row, its card, the
// Graph's node, ⌘K): on the desktop in a column beside its parent, on a
// phone as a page; read-only, titled by who opened it, live while it runs.
// Its card in the parent's conversation stays its summary.
//
// Before 0.0.22 its column's id named the parent and the card,
// "sub~<parent>~<item>", and it showed the card's record: such a column
// kept from then shows the conversation too.

const subColPrefix = "sub~"

// parseSubColumn reads a sub-agent column's id; false for a conversation's.
func parseSubColumn(id string) (parent, item string, ok bool) {
	rest, ok := strings.CutPrefix(id, subColPrefix)
	if !ok {
		return "", "", false
	}
	a, b, ok := strings.Cut(rest, "~")
	if !ok {
		return "", "", false
	}
	pa, err1 := url.PathUnescape(a)
	it, err2 := url.PathUnescape(b)
	if err1 != nil || err2 != nil || pa == "" || it == "" {
		return "", "", false
	}
	return pa, it, true
}

// openSubAgent is nui.OpenSubAgent: the parent's conversation (focused where
// it is open; else in place of the focused one, or beside it) and the
// sub-agent's own conversation, read-only, in a column right of it. False
// for a sub-agent the workspace does not know: the caller opens the parent
// at its card.
func openSubAgent(a *nui.App, ag client.Agent, beside bool) bool {
	if !knownSub(a.Workspace(), ag.ID) {
		return false
	}
	cs := columnsOf(a)
	cs.load(a)
	ids, parent := cs.ids.Peek(), ag.ParentID
	if beside && len(ids) > 0 && !slices.Contains(ids, parent) {
		cs.focus++
		ids = slices.Insert(slices.Clone(ids), cs.focus, parent)
	} else {
		ids, cs.focus = withColumn(ids, cs.focus, parent)
	}
	cs.ids.Set(ids)
	openBeside(a, ag.ID)
	return true
}

// knownSub: the workspace lists the sub-agent id, running or ended.
func knownSub(w *client.Workspace, id string) bool {
	if w == nil {
		return false
	}
	for _, list := range [][]client.Agent{w.Agents, w.EndedSubs} {
		for _, x := range list {
			if x.ID == id {
				return true
			}
		}
	}
	return false
}

// subOf is the id of the sub-agent its program ran inside det whose card
// is item id; "" for any other item.
func subOf(det *client.SessionDetail, w *client.Workspace, id string) string {
	for i := range det.Items {
		if it := &det.Items[i]; it.ID == id {
			return client.SubAgentID(w, det.Agent.ID, it.Sub)
		}
	}
	return ""
}

// subRecord is a column opened before 0.0.22 (its id names the parent and
// the card): the sub-agent's own conversation when the Hub has it, else its
// record from its parent's card: its head ("Opened by {parent} · read-only",
// no composer), its task, its steps and its last message.
func subRecord(p *nui.Page, id string, focused, alone func() bool) {
	parent, item, _ := parseSubColumn(id)
	d := loadDetail(p, parent)
	card := func() *client.Item {
		if det := d.Value(); det != nil {
			for i := range det.Items {
				if x := &det.Items[i]; x.ID == item && x.Sub != nil {
					return x
				}
			}
		}
		return nil
	}
	own := nui.Pick(p, func(w *client.Workspace) string {
		if x := card(); x != nil {
			return client.SubAgentID(w, parent, x.Sub)
		}
		return ""
	})
	has := func() bool { return card() != nil }
	ui.Show(func() bool { return d.Ready() && !has() }, func() {
		ui.Show(func() bool { return d.Value() == nil }, func() { nui.Empty(nui.T("Conversation not found"), nil) }, func() {
			nui.Empty(nui.T("This sub-agent's record is no longer in its parent's conversation"), nil)
		})
	})
	ui.Show(func() bool { return !d.Ready() }, func() { nui.Loading() })
	ui.Show(has, func() {
		ui.DynamicOn(own.Get, func(sid string) {
			record := func() { recordView(p, id, parent, d, card, focused, alone) }
			if sid == "" {
				record()
				return
			}
			det := loadDetail(p, sid)
			ui.Show(func() bool { x := det.Value(); return x != nil && ownConversation(x) }, func() {
				q := *p
				q.Rest = sid
				cv := newConvo(&q, sid, det, kindSub, false, focused, alone)
				cv.st.colID = id
				cv.page()
			}, record)
		})
	})
}

// ownConversation: the Hub served the sub-agent's own conversation (a Hub
// before 0.0.22 has only a line pointing at its parent's).
func ownConversation(d *client.SessionDetail) bool {
	return len(d.Items) > 0 && d.Items[0].ID != "sub"
}

// subHeadRow is the head of a sub-agent's column or page: col is the column
// it closes.
func subHeadRow(cv *convo, col, parent string, name func() string, status func() client.Status, by func() string) {
	k, p := nui.Tok(), cv.p
	row := ui.Row().Style(s.Gap(10), s.Padding(12, 16), s.MinHeight(64), s.NoShrink(true), s.Align(s.Center), s.BorderColor(k.Hairline), s.BorderWidth(0, 0, 1, 0))
	if p.Phone {
		row.Style(s.Padding(8, 12), s.MinHeight(56))
	}
	open := func() string { return nui.T("Open {0}", by()) }
	row.Children(func() {
		nui.Icon("people", 18).Style(s.TextColor(k.Text3))
		ui.Column().Style(s.Gap(2), s.MinWidth(0), s.Shrink(1), s.Grow(1)).Children(func() {
			ui.Row().Style(s.Gap(8), s.MinWidth(0), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return nui.MidTrunc(name(), 40) }).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1))
				ui.Text(func() string { word, _ := subAgentState(k, status()); return nui.T(word) }).Style(s.FontSize(nui.FSXs), s.FontWeight(600), s.TextColor(func() s.Color { _, col := subAgentState(k, status()); return col }), s.SingleLine(true), s.NoShrink(true))
				if !p.Phone {
					roleChip(client.Agent{Role: client.RoleSubagent})
				}
			})
			nui.Faint(func() string { return nui.T("Opened by {0} · read-only", by()) }).Style(s.SingleLine(true))
		})
		if parent != "" {
			label := open
			if p.Phone {
				label = func() string { return nui.T("Open") }
			}
			tall(p, nui.Btn(label, "", nui.BtnDefault, nui.BtnSm)).Style(s.NoShrink(true)).Tooltip(open).OnClick(func() { p.Go("/session/" + parent) })
		}
		if !p.Phone {
			nui.IconBtn("xmark", nui.T("Close this column"), 14).Key("close-sub").Style(s.NoShrink(true)).OnClick(func() {
				if !closeColumnOf(cv.app, col) && parent != "" {
					p.Replace("/session/" + parent)
				}
			})
		}
	})
}

// recordView is the record a parent's card keeps of a sub-agent.
func recordView(p *nui.Page, id, parent string, d *nui.Loaded[*client.SessionDetail], card func() *client.Item, focused, alone func() bool) {
	k := nui.Tok()
	last := ui.Untrack(card)
	sub := func() *client.SubAgentRef {
		if x := card(); x != nil {
			last = x
		}
		return last.Sub
	}
	cv := newConvo(p, parent, d, kindSub, false, focused, alone)
	cv.st = stateOf(p.App, id) // its own folds
	running := func() bool { return sub().Status == client.StatusRunning }
	subHeadRow(cv, id, parent, func() string { return cmp.Or(sub().Name, nui.T("Sub-agent")) }, func() client.Status { return sub().Status }, func() string { return nui.RoleName(cv.ag.Get()) })
	nui.Scroll().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(12, 16), s.Gap(10)).Children(func() {
			ui.Show(func() bool { return strings.TrimSpace(sub().Task) != "" }, func() {
				nui.Faint(nui.T("Its task"))
				ui.Text(func() string { return strings.TrimSpace(sub().Task) }).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2)).Selectable()
			})
			ui.Show(func() bool { return len(sub().Steps) > 0 }, func() {
				kit.Frost(ui.Column(), nui.RTile).Style(s.Padding(4, 0)).Children(func() { cv.subSteps(func(id string) string { return id }, sub) })
			})
			label, text := lastMessage(sub, running)
			ui.Show(func() bool { return text() != "" }, func() {
				nui.Faint(label)
				kit.Well(ui.Column().Style(s.Padding(8, 10)), nui.RBtn).Children(func() { markdown.View(text, cv.st.mdSoft) })
			})
		})
	})
}

// openedBy names the agent whose program runs the sub-agent.
func (cv *convo) openedBy() string {
	if a, ok := agentOf(cv.w(), cv.ag.Get().ParentID); ok {
		return nui.RoleName(a)
	}
	return nui.T("its parent")
}

// subHead is a sub-agent's head over its own conversation: its name, how it
// is, "Opened by {parent} · read-only", a way to its parent and, in a
// column, Close.
func (cv *convo) subHead() {
	subHeadRow(cv, cv.column(), ui.Untrack(cv.ag.Get).ParentID, func() string { return nui.RoleName(cv.ag.Get()) }, func() client.Status { return cv.ag.Get().Status }, cv.openedBy)
}

// subReadOnly takes the composer's place in a sub-agent's conversation: its
// program runs it for its parent, nobody writes to it.
func (cv *convo) subReadOnly() {
	ui.Row().Style(s.Justify(s.Center), s.Width(s.Fill)).Children(func() {
		nui.Faint(func() string {
			return nui.T("Read only. {0} runs this sub-agent; write to {0} to change its work.", cv.openedBy())
		}).Style(s.TextAlign(s.Center))
	})
}
