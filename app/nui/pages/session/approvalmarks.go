package session

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// An approval answered is no item of its own: its call's card shows the
// command already, so the answer is a small shield on the card's row,
// what was answered in its tooltip ("allow once", "allow once (auto)"),
// and a denial says so in a word. One still waiting keeps its card. An
// answer whose call is not in the items (older than the window, or a
// program that sends none) keeps its line.

// apMark is how a call's approval was answered.
type apMark struct {
	verdict string // as the item words it: "allow once (auto)"
	denied  bool
}

// approvalMarks are the items without the answered approvals that have
// their call among them, and the marks those leave on the calls' items
// (by item id). The items are not copied when nothing goes.
func approvalMarks(items []client.Item) ([]client.Item, map[string]apMark) {
	calls := map[string]string{} // tool call id → item id
	for i := range items {
		it := &items[i]
		switch {
		case it.Kind == "tool" && it.Tool != nil && it.Tool.ID != "":
			calls[it.Tool.ID] = it.ID
		case it.Kind == "subagent" && it.Sub != nil && it.Sub.ToolCall != "":
			calls[it.Sub.ToolCall] = it.ID
		}
	}
	var marks map[string]apMark
	var out []client.Item
	for i := range items {
		it := &items[i]
		if it.Kind == "permission" && it.Approval == "" {
			denied := strings.HasPrefix(it.Answer, "reject")
			id, ok := "", false
			if it.Tool != nil && it.Tool.ID != "" {
				id, ok = calls[it.Tool.ID]
			}
			// Allowed by a rule or the mode and with no call to mark (a
			// delegation shows as its sub-agent): nothing to look at.
			if ok || (it.Quiet && !denied) {
				if marks == nil {
					marks = map[string]apMark{}
					out = append(make([]client.Item, 0, len(items)), items[:i]...)
				}
				if ok {
					marks[id] = apMark{verdict: verdictOf(it), denied: denied}
				}
				continue
			}
		}
		if marks != nil {
			out = append(out, *it)
		}
	}
	if marks == nil {
		return items, nil
	}
	return out, marks
}

// verdictOf is what an answered approval's text says after its title.
func verdictOf(it *client.Item) string {
	if i := strings.LastIndex(it.Text, " · "); i >= 0 {
		return it.Text[i+len(" · "):]
	}
	return nui.T("Answered")
}

// apMarkView is a call's approval mark on its row: a shield, a denial in
// red with its word.
func apMarkView(c *ui.Context, st *state, key string) {
	m, ok := st.marks[key]
	if !ok {
		return
	}
	k := nui.Tok(c)
	tip := nui.T("Approval: {0}", m.verdict)
	if !m.denied {
		nui.Icon(c, "checkmark.shield", 12).TextColor(k.Text3).Shrink(0).Tooltip(tip)
		return
	}
	ui.Row(c).Gap(3).AlignItems(ui.Center).Shrink(0).Tooltip(tip).Children(func() {
		nui.Icon(c, "checkmark.shield", 12).TextColor(k.RedFG)
		ui.Text(c, nui.T("Denied")).FontSize(nui.FSXs).TextColor(k.RedFG).SingleLine()
	})
}

// answeredLine is an answered approval's line when it has no call to
// mark: its title's first line, cut short, and the answer.
func answeredLine(it *client.Item) string {
	title, verdict := it.Text, ""
	if i := strings.LastIndex(title, " · "); i >= 0 {
		title, verdict = title[:i], title[i:]
	}
	if i := strings.IndexByte(title, '\n'); i >= 0 {
		title = strings.TrimSpace(title[:i]) + " …"
	}
	return nui.MidTrunc(strings.TrimSpace(title), 80) + verdict
}
