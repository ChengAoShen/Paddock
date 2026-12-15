package session

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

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

// subColumnID is the column id of the card item of parent's conversation.
func subColumnID(parent, item string) string {
	return subColPrefix + subEscape(parent) + "~" + subEscape(item)
}

// subEscape escapes a part of a column id, its "~" too.
func subEscape(s string) string {
	return strings.ReplaceAll(url.PathEscape(s), "~", "%7E")
}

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

// openSubAgent is nui.OpenSubAgent: the parent's conversation (focused
// where it is open; else in place of the focused one, or beside it) and
// the sub-agent's own conversation, read-only, in a column right of it.
// False for a sub-agent the workspace does not know: the caller opens the
// parent at its card.
func openSubAgent(a *nui.App, ag client.Agent, beside bool) bool {
	parent := ag.ParentID
	if !knownSub(a.Workspace(), ag.ID) {
		return false
	}
	cs := columnsOf(a)
	cs.load(a)
	switch i := slices.Index(cs.ids, parent); {
	case i >= 0:
		cs.focus = i
	case len(cs.ids) == 0:
		cs.ids, cs.focus = []string{parent}, 0
	case beside:
		cs.focus++
		cs.ids = slices.Insert(cs.ids, cs.focus, parent)
	default:
		cs.ids[cs.focus] = parent
	}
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
// the card): the sub-agent's own conversation when the Hub has it, else
// its record from its parent's card: its head ("Opened by {parent} ·
// read-only", no composer), its task, its steps and its last message.
func subRecord(c *ui.Context, p *nui.Page, id string, w *client.Workspace) {
	k := nui.Tok(c)
	parent, item, _ := parseSubColumn(id)
	d := loadDetail(p, parent)
	switch {
	case !d.Ready:
		nui.Loading(c)
		return
	case d.Value == nil:
		nui.Empty(c, nui.T("Conversation not found"), nil)
		return
	}
	var it *client.Item
	for i := range d.Value.Items {
		if x := &d.Value.Items[i]; x.ID == item && x.Sub != nil {
			it = x
		}
	}
	if it == nil {
		nui.Empty(c, nui.T("This sub-agent's record is no longer in its parent's conversation"), nil)
		return
	}
	sub := it.Sub
	if sid := client.SubAgentID(w, parent, sub); sid != "" {
		if sd := loadDetail(p, sid); sd.Value != nil && ownConversation(sd.Value) {
			q := *p
			q.Rest = sid
			sst := stateOf(p.App, sid)
			sst.colID = id
			panel := ui.Column(c).Grow(1).MinHeight(0)
			panel.Children(func() {
				shown(c, &q, sst, sd.Value, w, false)
				header(c, &q, sst, sd.Value, w)
				conversation(c, &q, sst, sd.Value, w, panel)
			})
			return
		}
	}
	st := stateOf(p.App, id)
	st.dir, st.home = stateOf(p.App, parent).dir, stateOf(p.App, parent).home
	name := cmp.Or(sub.Name, nui.T("Sub-agent"))
	subHeadRow(c, p, id, parent, name, sub.Status, nui.RoleName(d.Value.Agent))
	nui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(12, 16).Gap(10).Children(func() {
			if t := strings.TrimSpace(sub.Task); t != "" {
				nui.Faint(c, nui.T("Its task"))
				ui.Text(c, t).FontSize(nui.FSSm).TextColor(k.Text2).Selectable()
			}
			if len(sub.Steps) > 0 {
				card(c).Padding(4, 0).Children(func() {
					for i, s := range sub.Steps {
						if s != nil {
							toolRow(c.Key(i), p, st, s.ID, s, 0, rowHeight(p, 32), false)
						}
					}
				})
			}
			label, text := "Latest message", sub.Message
			if sub.Final != "" {
				label, text = "Final message", sub.Final
			} else if sub.Status != client.StatusRunning {
				label, text = "Final message", cmp.Or(text, sub.Summary)
			}
			if text != "" {
				nui.Faint(c, nui.T(label))
				kit.Well(c, ui.Column(c).Padding(8, 10), nui.RBtn).Children(func() { markdown.View(c, text, &st.mdSoft) })
			}
		})
	})
}

// ownConversation: the Hub served the sub-agent's own conversation (a Hub
// before 0.0.22 has only a line pointing at its parent's).
func ownConversation(d *client.SessionDetail) bool {
	return len(d.Items) > 0 && d.Items[0].ID != "sub"
}

// subHead is a sub-agent's head over its own conversation: its name, how
// it is, "Opened by {parent} · read-only", a way to its parent and, in a
// column, Close.
func subHead(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	a := d.Agent
	by := nui.T("its parent")
	if w != nil {
		for _, x := range w.Agents {
			if x.ID == a.ParentID {
				by = nui.RoleName(x)
			}
		}
	}
	col := cmp.Or(st.colID, a.ID)
	subHeadRow(c, p, col, a.ParentID, nui.RoleName(a), a.Status, by)
}

// subHeadRow is the head of a sub-agent's column or page: col is the
// column it closes.
func subHeadRow(c *ui.Context, p *nui.Page, col, parent, name string, status client.Status, by string) {
	k := nui.Tok(c)
	word, color := subAgentState(k, status)
	row := ui.Row(c).Gap(10).Padding(12, 16).MinHeight(64).Shrink(0).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline)
	if p.Phone {
		row.Padding(8, 12).MinHeight(56)
	}
	row.Children(func() {
		nui.Icon(c, "people", 18).TextColor(k.Text3)
		ui.Column(c).Gap(2).MinWidth(0).Shrink(1).Children(func() {
			ui.Row(c).Gap(8).MinWidth(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, nui.MidTrunc(name, 40)).FontSize(15).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1)
				ui.Text(c, nui.T(word)).FontSize(nui.FSXs).FontWeight(600).TextColor(color).SingleLine().Shrink(0)
				if !p.Phone {
					roleChip(c, client.Agent{Role: client.RoleSubagent})
				}
			})
			nui.Faint(c, nui.T("Opened by {0} · read-only", by)).SingleLine()
		})
		ui.Spacer(c)
		if parent != "" {
			label := nui.T("Open {0}", by)
			if p.Phone {
				label = nui.T("Open")
			}
			if nui.Btn(c, label, "", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("Open {0}", by)).Clicked() {
				p.Go("/session/" + parent)
			}
		}
		if !p.Phone && nui.IconBtn(c.Key("close-sub"), "xmark", nui.T("Close this column"), 14).Clicked() {
			if !closeColumnOf(p.App, col) && parent != "" {
				p.Replace("/session/" + parent)
			}
		}
	})
}

// subReadOnly takes the composer's place in a sub-agent's conversation:
// its program runs it for its parent, nobody writes to it.
func subReadOnly(c *ui.Context, p *nui.Page, d *client.SessionDetail, w *client.Workspace) {
	by := nui.T("its parent")
	if w != nil {
		for _, x := range w.Agents {
			if x.ID == d.Agent.ParentID {
				by = nui.RoleName(x)
			}
		}
	}
	ui.Row(c).Justify(ui.Center).FillWidth().Children(func() {
		nui.Faint(c, nui.T("Read only. {0} runs this sub-agent; write to {0} to change its work.", by)).TextAlign(ui.Center)
	})
}
