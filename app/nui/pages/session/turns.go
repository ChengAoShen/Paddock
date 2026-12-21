package session

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A finished turn folds to what it came to: the person's message, one
// line "Worked for 4 min · 32 steps ›", the agent's last reply and what
// else it wrote at length (with
// an error, a step that failed or still runs, an approval still waiting, a
// deliverable). The line opens the work again. The turn running never
// folds. Turns fold unless the setting "Fold finished turns" (Settings ›
// General › Messages) is turned off.

// turn is a turn of the conversation, from the person's message (head,
// an index of items) to before the next.
type turn struct {
	head, end int
	key       string        // where its open state is kept
	took      time.Duration // from the message to its last item; 0 unknown
	steps     int           // its calls and the teammates it started
	open      bool
}

// hiddenSet is which items a folded turn hides, by index (nil: none).
type hiddenSet []bool

func (h hiddenSet) has(i int) bool { return i < len(h) && h[i] }

// turnsOf are the turns of items that fold (not one running), and the
// items a folded one hides. It runs at each build of the conversation, so
// it keeps to two slices as long as the items, not a map of them.
func turnsOf(items []client.Item, st *state, w *client.Workspace, busy bool) (map[int]*turn, hiddenSet) {
	var starts []int
	for i := range items {
		if it := &items[i]; startsTurn(it) {
			starts = append(starts, i)
		}
	}
	if !busy {
		starts = append(starts, len(items)) // the last turn is over too
	}
	heads := make(map[int]*turn, len(starts))
	var hidden hiddenSet
	keep := make([]bool, len(items))
	for n := 0; n+1 < len(starts); n++ {
		t := &turn{head: starts[n], end: starts[n+1]}
		kept(items, t, w, keep)
		folds := false
		for i := t.head + 1; i < t.end; i++ {
			if !keep[i] {
				folds = true
				break
			}
		}
		if !folds {
			continue // nothing to fold away
		}
		t.key = items[t.head].ID + "\x00turn"
		for i := t.head + 1; i < t.end; i++ {
			if it := &items[i]; it.Kind == "tool" || it.Kind == "subagent" {
				t.steps++
			}
		}
		for i := t.end - 1; i > t.head; i-- {
			if at := items[i].Time; !at.IsZero() && !items[t.head].Time.IsZero() {
				t.took = at.Sub(items[t.head].Time)
				break
			}
		}
		// A search's match in what is folded opens the turn.
		if st.find.show != "" || st.find.open && st.find.at < len(st.find.ids) {
			for i := t.head + 1; i < t.end; i++ {
				id := items[i].ID
				if !keep[i] && (st.find.show == id || (st.find.open && st.find.at < len(st.find.ids) && st.find.ids[st.find.at] == id)) {
					st.open[t.key] = true
				}
			}
		}
		t.open = st.open[t.key]
		heads[t.head] = t
		if !t.open {
			if hidden == nil {
				hidden = make(hiddenSet, len(items))
			}
			for i := t.head + 1; i < t.end; i++ {
				hidden[i] = !keep[i]
			}
		}
	}
	return heads, hidden
}

// substantial is an agent's text that is more than a line on the way
// ("Let me look at the tests."): several paragraphs or lines, or long.
func substantial(text string) bool {
	text = strings.TrimSpace(text)
	return utf8.RuneCountInString(text) >= 240 || strings.Count(text, "\n") >= 3
}

// startsTurn: the person's message, or a message Paddock or the team
// handed the agent (a note of where a prompt came from), begins a turn of
// its own; a steered message belongs to the turn running.
func startsTurn(it *client.Item) bool {
	if it.Kind == "user" {
		return !it.Steered
	}
	return it.Kind == "notice" && it.Note != nil && strings.HasPrefix(it.Note.Kind, "prompt_")
}

// kept marks in keep the items of a turn that show when it is folded: its
// last reply, its errors, its steps that failed or still run, its
// deliverables and the approvals still waiting (the person's or an
// agent's). keep is as long as items;
// only the turn's part is written.
func kept(items []client.Item, t *turn, w *client.Workspace, keep []bool) {
	clear(keep[t.head:t.end])
	for i := t.end - 1; i > t.head; i-- {
		if items[i].Kind == "agent" && items[i].Text != "" {
			keep[i] = true
			break
		}
	}
	for i := t.head + 1; i < t.end; i++ {
		it := &items[i]
		switch {
		case it.Kind == "agent" && substantial(it.Text):
			// What it wrote at length on the way (findings, a report
			// before it waited for more) is said to the person: folding it
			// away left "the report is above" over nothing.
			keep[i] = true
		case it.Kind == "error", it.Kind == "deliverable":
			keep[i] = true
		case it.Kind == "tool" && it.Tool != nil && it.Tool.Status != "completed":
			keep[i] = true // failed, or still running
		case it.Approval != "" && w != nil:
			// the person's, or one the agent that delegated the work
			// handles (the person may step in)
			for _, l := range [][]client.Approval{w.Approvals, w.Routed} {
				for _, ap := range l {
					if ap.ID == it.Approval {
						keep[i] = true
					}
				}
			}
		}
	}
}

// turnLine is a folded turn's line: how long it worked, and a chevron
// that opens it (or, open, folds it again).
func turnLine(c *ui.Context, st *state, t *turn) {
	k := nui.Tok(c)
	label := nui.T("Show the work")
	if t.took >= time.Second {
		label = nui.T("Worked for {0}", spanText(t.took))
	}
	switch {
	case t.steps == 1:
		label += " · " + nui.T("1 step")
	case t.steps > 1:
		label += " · " + nui.T("{0} steps", t.steps)
	}
	ui.Row(c).Children(func() {
		b := ui.ButtonBase(c).Gap(4).Padding(2, 8).Margin(0, -8).Radius(nui.RBtn).Shrink(1).MinWidth(0).Label(label).Expanded(t.open)
		if b.Hovered() {
			b.Background(k.Hover)
		}
		if b.Clicked() {
			toggle(st, t.key)
		}
		b.Children(func() {
			ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Shrink(1)
			ui.Box(c).TextColor(k.Text3).Rotate(b.Animate("chev", b2f(t.open)*90, 150e6)).Children(func() { nui.Icon(c, "chevron.right", 11) })
		})
	})
}
