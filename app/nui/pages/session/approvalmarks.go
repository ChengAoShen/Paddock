package session

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// An approval answered is no item of its own: its call's card shows the
// command already, so the answer is a small shield on the card's row,
// what was answered in its tooltip ("allow once", "allow once (auto)"),
// and a denial says so in a word. One still waiting keeps its card. An
// answer whose call is not in the items (older than the window, or a
// question) keeps one faint line, unless a rule or the mode gave it.

// apMark is how a call's approval was answered.
type apMark struct {
	verdict string // as the item words it: "allow once (auto)"
	denied  bool
}

// approvalMarks are the items without the answered approvals that have
// their call among them, and the marks those leave on the calls' items
// (by item id). An approval something is anchored to stays. The items
// are not copied when nothing goes.
func approvalMarks(items []client.Item, anchored map[string]bool) ([]client.Item, map[string]apMark) {
	var marks map[string]apMark
	var out []client.Item
	for i := range items {
		it := &items[i]
		if it.Kind == "permission" && it.Approval == "" && !anchored[it.ID] {
			denied := strings.HasPrefix(it.Answer, "reject")
			id, ok := callOf(items, i)
			// Allowed by a rule or the mode and with no call to mark (a
			// delegation shows as its sub-agent): nothing to look at.
			if ok || (it.Quiet && !denied) {
				if marks == nil {
					marks = map[string]apMark{}
					out = append(make([]client.Item, 0, len(items)), items[:i]...)
				}
				// Two answers for one call: a denial wins.
				if old, had := marks[id]; ok && (!had || !old.denied) {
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

// nearTitle is how far from an approval its call may be found by title
// alone (a program whose approval names no call id, or another one).
const nearTitle = 12

// callOf is the item of the call the approval items[i] asked for: the
// nearest with its call id (ids may repeat across resumed sessions), else
// the nearest close by with its title.
func callOf(items []client.Item, i int) (string, bool) {
	ap := items[i].Tool
	if ap == nil {
		return "", false
	}
	want := plainTitle(ap.Title)
	if want == "" {
		want = plainTitle(items[i].Text)
	}
	byTitle := ""
	for d := 1; d < len(items); d++ {
		if d > nearTitle && (byTitle != "" || ap.ID == "") {
			break
		}
		for _, j := range [2]int{i - d, i + d} {
			if j < 0 || j >= len(items) {
				continue
			}
			x := &items[j]
			id, title := "", ""
			switch {
			case x.Kind == "tool" && x.Tool != nil:
				id, title = x.Tool.ID, plainTitle(x.Tool.Title)
			case x.Kind == "subagent" && x.Sub != nil:
				id = x.Sub.ToolCall
			default:
				continue
			}
			if ap.ID != "" && id == ap.ID {
				return x.ID, true
			}
			if byTitle == "" && d <= nearTitle && title != "" && title == want {
				byTitle = x.ID
			}
		}
	}
	return byTitle, byTitle != ""
}

// plainTitle is a call's title to compare: trimmed, without backquotes.
func plainTitle(s string) string { return strings.Trim(strings.TrimSpace(s), "`") }

// verdictOf is what an answered approval's text says after its title.
func verdictOf(it *client.Item) string {
	if i := strings.LastIndex(it.Text, " · "); i >= 0 {
		return it.Text[i+len(" · "):]
	}
	return nui.T("Answered")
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

// apMarkView is a call's approval mark on its row: a shield, a denial in red
// with its word.
func (cv *convo) apMarkView(key string) {
	k := nui.Tok()
	ui.DynamicOn(func() apMark { return cv.tl.Get().marks[key] }, func(m apMark) {
		if m == (apMark{}) {
			return
		}
		tip := nui.T("Approval: {0}", m.verdict)
		if !m.denied {
			nui.Icon("checkmark.shield", 12).Style(s.TextColor(k.Text3), s.NoShrink(true)).Tooltip(tip)
			return
		}
		ui.Row().Style(s.Gap(3), s.Align(s.Center), s.NoShrink(true)).Tooltip(tip).Children(func() {
			nui.Icon("checkmark.shield", 12).Style(s.TextColor(k.RedFG))
			ui.Text(nui.T("Denied")).Style(s.FontSize(nui.FSXs), s.TextColor(k.RedFG), s.SingleLine(true))
		})
	})
}
