package session

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// findState is the find bar's (⌘F): what is looked for, the items that
// hold it, and which of them is the one shown.
type findState struct {
	open bool
	q    string
	gen  int // bumped by ⌘F, so that the field takes the focus again

	ids []string        // the matching items, oldest first
	hit map[string]bool // the same, as a set
	at  int             // the current match, an index of ids
	key string          // what ids were found for: the query and the items
	// lastQ is the query ids are of.
	lastQ string

	// show is an item to scroll to (and open) in the next frame.
	show string
	// pages are the pages of older items read for this search so far.
	pages int
}

// maxFindPages bounds how much history one search reads: 100 items a page.
const maxFindPages = 50

// openFind opens the find bar (⌘F), or puts the cursor back in it.
func openFind(st *state) {
	if !st.find.open {
		st.find.pages = 0
	}
	st.find.open = true
	st.find.gen++
}

func closeFind(st *state) {
	st.find = findState{}
}

// itemText is the text of an item that a search covers: what it says, and
// for a tool call its title, paths, input, diff and output (the folded
// parts too; a search is over the items, not what is drawn).
func itemText(it *client.Item) string {
	var parts []string
	add := func(s ...string) {
		for _, x := range s {
			if x != "" {
				parts = append(parts, x)
			}
		}
	}
	add(it.Text)
	if tc := it.Tool; tc != nil {
		add(tc.Title)
		add(tc.Locations...)
		add(tc.Input, tc.Diff, tc.Output)
	}
	if sub := it.Sub; sub != nil {
		add(sub.Name, sub.Task, sub.Summary, sub.Message, sub.Final)
		for _, s := range sub.Steps {
			add(s.Title, s.Input, s.Output)
		}
	}
	add(it.Files...)
	return strings.Join(parts, "\n")
}

// foldable: items whose text can be inside a fold that is closed.
func foldable(it *client.Item) bool {
	switch it.Kind {
	case "thought", "tool":
		return true
	case "subagent":
		return it.Sub != nil && it.Sub.SessionID == ""
	case "user":
		return sysRe.MatchString(it.Text) && len(it.Images) == 0
	}
	return false
}

// findHits finds the items holding the query, again when the query or the
// items changed (a streaming reply counts as a change by its length).
func findHits(st *state, items []client.Item) {
	f := &st.find
	q := strings.ToLower(strings.TrimSpace(f.q))
	key := q
	if n := len(items); n > 0 {
		key = fmt.Sprintf("%s\x00%d\x00%s\x00%s\x00%d", q, n, items[0].ID, items[n-1].ID, len(itemText(&items[n-1])))
	}
	if key == f.key {
		return
	}
	f.key = key
	fresh := q != f.lastQ || len(f.ids) == 0 // a new query, or the first match
	cur := ""
	if f.at < len(f.ids) {
		cur = f.ids[f.at]
	}
	f.lastQ = q
	f.ids, f.hit = nil, map[string]bool{}
	if q != "" {
		for i := range items {
			if strings.Contains(strings.ToLower(itemText(&items[i])), q) {
				f.ids = append(f.ids, items[i].ID)
				f.hit[items[i].ID] = true
			}
		}
	}
	// A new query starts at the latest match; the same one stays on its
	// match as items load above it or stream in below.
	f.at = max(len(f.ids)-1, 0)
	if !fresh {
		for i, id := range f.ids {
			if id == cur {
				f.at = i
			}
		}
	}
	if fresh && len(f.ids) > 0 {
		f.show = f.ids[f.at]
	}
}

// findStep moves to the next (or the previous) match, around.
func findStep(st *state, by int) {
	f := &st.find
	n := len(f.ids)
	if n == 0 {
		return
	}
	f.at = ((f.at+by)%n + n) % n
	f.show = f.ids[f.at]
}

// findBar is the find bar over the conversation: the query, "3 of 12",
// previous and next (Shift+Enter and Enter), and close (Escape).
func findBar(c *ui.Context, p *nui.Page, st *state, searching bool) {
	k := nui.Tok(c)
	f := &st.find
	if c.Shortcut(0, ui.KeyEscape) {
		closeFind(st)
		return
	}
	ui.Row(c).Gap(8).Padding(6, 12).Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Label(nui.T("Find in conversation")).Children(func() {
		nui.Icon(c, "search", 14).TextColor(k.Text3)
		in := kit.Fill(ui.TextInput(c.Key(f.gen), &f.q).AutoFocus().FontSize(nui.FSSm).Grow(1).MinWidth(0).Height(30).Padding(0, 8), k.FieldBG, nui.RBtn).Border(1, k.BtnBorder).Placeholder(nui.T("Find in conversation")).PlaceholderColor(k.Placeholder).
			Label(nui.T("Find in conversation"))
		in.OnTextKey(func(tk ui.TextKey) bool {
			switch {
			case tk.Key == ui.KeyEnter && tk.Mods == 0:
				findStep(st, 1)
				return true
			case tk.Key == ui.KeyEnter && tk.Mods == ui.Shift:
				findStep(st, -1)
				return true
			case tk.Key == ui.KeyEscape && tk.Mods == 0:
				closeFind(st)
				return true
			}
			return false
		})
		n := len(f.ids)
		switch {
		case strings.TrimSpace(f.q) == "":
		case n > 0:
			nui.Faint(c, nui.T("{0} of {1}", f.at+1, n)).SingleLine().Shrink(0)
		case searching:
			nui.Faint(c, nui.T("Searching earlier messages…")).SingleLine().Shrink(0)
		default:
			nui.Faint(c, nui.T("No matches")).SingleLine().Shrink(0)
		}
		if n > 0 && searching {
			nui.Faint(c, nui.T("Searching earlier messages…")).SingleLine().Shrink(0)
		}
		if nui.IconBtn(c, "chevron.up", nui.T("Previous match")+" (⇧⏎)", 12).Clicked() {
			findStep(st, -1)
		}
		if nui.IconBtn(c, "chevron.down", nui.T("Next match")+" (⏎)", 12).Clicked() {
			findStep(st, 1)
		}
		if nui.IconBtn(c, "xmark", nui.T("Close")+" (Esc)", 12).Clicked() {
			closeFind(st)
		}
	})
}
