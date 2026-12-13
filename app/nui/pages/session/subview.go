package session

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
)

// A sub-agent its program opened inside a conversation (Claude Code's
// Task/Agent tool) has no conversation of its own: its record is the card
// in its parent's, with its steps and its final message. On the desktop a
// click on the card opens that record in a column beside the parent,
// read-only, titled by who opened it (docs/archive/PLAN-整修.md 3.1). Its column's
// id names the parent and the card: "sub~<parent>~<item>".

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
// the sub-agent's record in a column right of it. False when the parent's
// conversation is not read yet or has no card of it: the caller opens the
// parent at the card, and shown opens the record once the card is there.
func openSubAgent(a *nui.App, ag client.Agent, beside bool) bool {
	parent := ag.ParentID
	d := nui.Load(a, "session:"+parent, func(ctx context.Context, s client.Source) (*client.SessionDetail, error) {
		return s.Session(ctx, parent)
	})
	if d.Value == nil {
		return false
	}
	item := subCardOf(d.Value, a.Workspace(), ag.ID)
	if item == "" || !inProgramCard(d.Value, item) {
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
	openBeside(a, subColumnID(parent, item))
	return true
}

// inProgramCard says whether item id of det is the card of a sub-agent
// its program ran inside it: no conversation of its own to open.
func inProgramCard(det *client.SessionDetail, id string) bool {
	for i := range det.Items {
		if it := &det.Items[i]; it.ID == id {
			return it.Sub != nil && it.Sub.SessionID == ""
		}
	}
	return false
}

// subRecord is a sub-agent's read-only record, from its parent's
// conversation: its head ("Opened by {parent} · read-only", no composer),
// its task, its steps and its last message.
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
	st := stateOf(p.App, id)
	st.dir = stateOf(p.App, parent).dir
	word, col := subAgentState(k, sub.Status)
	name := cmp.Or(sub.Name, nui.T("Sub-agent"))
	by := nui.RoleName(d.Value.Agent)
	ui.Row(c).Gap(10).Padding(12, 16).MinHeight(64).Shrink(0).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
		nui.Icon(c, "people", 18).TextColor(k.Text3)
		ui.Column(c).Gap(2).MinWidth(0).Shrink(1).Children(func() {
			ui.Row(c).Gap(8).MinWidth(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, nui.MidTrunc(name, 40)).FontSize(15).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1)
				ui.Text(c, nui.T(word)).FontSize(nui.FSXs).FontWeight(600).TextColor(col).SingleLine().Shrink(0)
				roleChip(c, client.Agent{Role: client.RoleSubagent})
			})
			nui.Faint(c, nui.T("Opened by {0} · read-only", by)).SingleLine()
		})
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Open {0}", by), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			p.Go("/session/" + parent)
		}
		if nui.IconBtn(c.Key("close-sub"), "xmark", nui.T("Close this column"), 14).Clicked() {
			if !closeColumnOf(p.App, id) {
				p.Replace("/session/" + parent)
			}
		}
	})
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
				ui.Column(c).Padding(8, 10).Radius(nui.RBtn).Background(k.Well).Children(func() { markdown.View(c, text, &st.mdSoft) })
			}
		})
	})
}
