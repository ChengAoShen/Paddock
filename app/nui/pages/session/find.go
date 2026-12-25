package session

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// findState is the find bar's (⌘F): what is looked for, and the item of the
// match shown.
type findState struct {
	open *ui.Signal[bool]
	q    *ui.Signal[string]
	cur  *ui.Signal[string] // the current match, an item's id
	// pages are the pages of older items read for this search so far.
	pages *ui.Signal[int]
	focus func() // puts the cursor in the field, while it shows
}

// maxFindPages bounds how much history one search reads: 100 items a page.
const maxFindPages = 50

// openFind opens the find bar (⌘F), or puts the cursor back in it.
func openFind(st *state) {
	f := st.find
	if f.open.Peek() {
		if f.focus != nil {
			f.focus()
		}
		return
	}
	f.pages.Set(0)
	f.open.Set(true)
}

func closeFind(st *state) {
	f := st.find
	f.open.Set(false)
	f.q.Set("")
	f.cur.Set("")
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

// findHits finds the items holding the query.
func findHits(q string, items []client.Item) found {
	f := found{hit: map[string]bool{}}
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return f
	}
	for i := range items {
		if strings.Contains(strings.ToLower(itemText(&items[i])), q) {
			f.ids = append(f.ids, items[i].ID)
			f.hit[items[i].ID] = true
		}
	}
	return f
}

func newFind() *findState {
	return &findState{open: ui.NewSignal(false), q: ui.NewSignal(""), cur: ui.NewSignal(""), pages: ui.NewSignal(0)}
}

// found are the matches of a search: the items that hold it, oldest first.
type found struct {
	ids []string
	hit map[string]bool
}

// findStep is the match by steps from cur, around; "" with none.
func (f found) step(cur string, by int) string {
	n := len(f.ids)
	if n == 0 {
		return ""
	}
	return f.ids[((slices.Index(f.ids, cur)+by)%n+n)%n]
}

// findBar is the find bar over the conversation: the query, "3 of 12",
// previous and next (Shift+Enter and Enter), and close (Escape). A search
// covers the items, not what is drawn: those before the window are read a
// page at a time until it has all it can.
func (cv *convo) findBar() {
	k, st, f := nui.Tok(), cv.st, cv.st.find
	hits := ui.NewMemoFunc(func() found { return findHits(f.q.Get(), cv.tl.Get().items) }, func(a, b found) bool { return slices.Equal(a.ids, b.ids) })
	searching := func() bool {
		return strings.TrimSpace(f.q.Get()) != "" && cv.tl.Get().older && f.pages.Get() < maxFindPages
	}
	// A new query starts at the latest match; the same one stays on its
	// match as items load above it or stream in below.
	type look struct{ q, last string }
	ui.Watch(func() look {
		l := look{q: strings.TrimSpace(f.q.Get())}
		if ids := hits.Get().ids; len(ids) > 0 {
			l.last = ids[len(ids)-1]
		}
		return l
	}, func(v, was look) {
		if v.q == was.q && hits.Peek().hit[f.cur.Peek()] {
			return
		}
		f.cur.Set(v.last)
		if v.last != "" {
			st.seek.Set(v.last)
		}
	})
	ui.WatchFunc(func() bool { cv.tl.Get(); return searching() && !st.loadingOlder.Get() }, func(on, _ bool) {
		if on {
			f.pages.Update(func(n int) int { return n + 1 })
			cv.loadOlder()
		}
	}, nil)
	step := func(by int) {
		if id := hits.Peek().step(f.cur.Peek(), by); id != "" {
			f.cur.Set(id)
			st.seek.Set(id)
		}
	}
	ui.Shortcut(0, ui.KeyEscape, func() { closeFind(st) })
	ui.Row().Style(s.Gap(8), s.Padding(6, 12), s.NoShrink(true), s.BorderColor(k.Hairline), s.BorderWidth(0, 0, 1, 0)).Label(nui.T("Find in conversation")).Children(func() {
		nui.Icon("search", 14).Style(s.TextColor(k.Text3))
		in := ui.TextInput(f.q).Placeholder(nui.T("Find in conversation")).OnTextKey(func(tk ui.TextKey) bool {
			switch {
			case tk.Key == ui.KeyEnter && tk.Mods == 0:
				step(1)
			case tk.Key == ui.KeyEnter && tk.Mods == ui.Shift:
				step(-1)
			case tk.Key == ui.KeyEscape && tk.Mods == 0:
				closeFind(st)
			default:
				return false
			}
			return true
		})
		field := kit.Fill(in.Element, k.FieldBG, nui.RBtn).Style(s.FontSize(nui.FSSm), s.Grow(1), s.MinWidth(0), s.Height(30), s.Padding(0, 8), s.BorderWidth(1), s.BorderColor(k.BtnBorder), s.PlaceholderColor(k.Placeholder)).
			Label(nui.T("Find in conversation")).AutoFocus()
		f.focus = func() { field.Focus() }
		ui.OnCleanup(func() { f.focus = nil })
		nui.ShownLine(func() string {
			ids := hits.Get().ids
			switch {
			case strings.TrimSpace(f.q.Get()) == "":
				return ""
			case len(ids) > 0:
				return nui.T("{0} of {1}", slices.Index(ids, f.cur.Get())+1, len(ids))
			case searching():
				return nui.T("Searching earlier messages…")
			}
			return nui.T("No matches")
		}, nil, faintLine)
		nui.ShownLine(func() string {
			if len(hits.Get().ids) > 0 && searching() {
				return nui.T("Searching earlier messages…")
			}
			return ""
		}, nil, faintLine)
		nui.IconBtn("chevron.up", nui.T("Previous match")+nui.KeysText(" (⇧⏎)"), 12).OnClick(func() { step(-1) })
		nui.IconBtn("chevron.down", nui.T("Next match")+" (⏎)", 12).OnClick(func() { step(1) })
		nui.IconBtn("xmark", nui.T("Close")+" (Esc)", 12).OnClick(func() { closeFind(st) })
	})
}

// faintLine is a small line that keeps its width.
var faintLine = s.Of(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text3), s.SingleLine(true), s.NoShrink(true))

// foundLook marks what a search found: the current match in the accent, the
// others tinted.
func (cv *convo) foundLook(id string, it *ui.Memo[*client.Item]) s.Attr {
	k, f := nui.Tok(), cv.st.find
	hit := ui.NewMemo(func() bool {
		return f.open.Get() && len(findHits(f.q.Get(), []client.Item{*it.Get()}).ids) > 0
	})
	return s.Of(
		s.When(hit, s.Radius(nui.RTile), s.Padding(4, 8), s.Margin(-4, -8), s.Background(k.Hover)),
		s.When(func() bool { return hit.Get() && f.cur.Get() == id }, s.Background(k.AccentSoft), s.BorderWidth(1), s.BorderColor(k.Accent)))
}
