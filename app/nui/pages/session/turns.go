package session

import (
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A finished turn folds to what it came to: the person's message, one
// line "Worked for 4 min · 32 steps ›", and the agent's last reply (with
// an error, a step that failed or still runs, an approval still waiting, a
// deliverable). The line opens the work again. The turn running never
// folds. Turns fold unless the setting "Fold finished turns" (the
// header's ⋯) is turned off.

// turn is a turn of the conversation, from the person's message (head,
// an index of items) to before the next.
type turn struct {
	head, end int
	key       string        // where its open state is kept
	took      time.Duration // from the message to its last item; 0 unknown
	steps     int           // its calls and the teammates it started
	open      bool
}

// turnsOf are the turns of items that fold (not one running), and the
// items a folded one hides.
func turnsOf(items []client.Item, st *state, w *client.Workspace, busy bool) (map[int]*turn, map[int]bool) {
	var starts []int
	for i := range items {
		if it := &items[i]; it.Kind == "user" && !it.Steered {
			starts = append(starts, i)
		}
	}
	heads, hidden := map[int]*turn{}, map[int]bool{}
	if !busy {
		starts = append(starts, len(items)) // the last turn is over too
	}
	for n := 0; n+1 < len(starts); n++ {
		t := &turn{head: starts[n], end: starts[n+1], key: items[starts[n]].ID + "\x00turn"}
		keep := kept(items, t, w)
		var hide []int
		for i := t.head + 1; i < t.end; i++ {
			if !keep[i] {
				hide = append(hide, i)
			}
		}
		if len(hide) == 0 {
			continue // nothing to fold away
		}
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
		for _, i := range hide {
			id := items[i].ID
			if st.find.show == id || (st.find.open && st.find.at < len(st.find.ids) && st.find.ids[st.find.at] == id) {
				st.open[t.key] = true
			}
		}
		t.open = st.open[t.key]
		heads[t.head] = t
		if !t.open {
			for _, i := range hide {
				hidden[i] = true
			}
		}
	}
	return heads, hidden
}

// kept are the items of a turn that show when it is folded: its last
// reply, its errors, its steps that failed or still run, its deliverables
// and the approvals still waiting.
func kept(items []client.Item, t *turn, w *client.Workspace) map[int]bool {
	keep := map[int]bool{}
	for i := t.end - 1; i > t.head; i-- {
		if items[i].Kind == "agent" && items[i].Text != "" {
			keep[i] = true
			break
		}
	}
	for i := t.head + 1; i < t.end; i++ {
		it := &items[i]
		switch {
		case it.Kind == "error", it.Kind == "deliverable":
			keep[i] = true
		case it.Kind == "tool" && it.Tool != nil && it.Tool.Status != "completed":
			keep[i] = true // failed, or still running
		case it.Approval != "" && w != nil:
			for _, ap := range w.Approvals {
				if ap.ID == it.Approval {
					keep[i] = true
				}
			}
		}
	}
	return keep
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
