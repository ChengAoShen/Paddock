package session

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// turn is a turn of the conversation, from the person's message (head, an
// index of items) to before the next.
type turn struct {
	head, end int
	key       string        // where its open state is kept
	took      time.Duration // from the message to its last item; 0 unknown
	steps     int           // its calls and the teammates it started
	keep      []bool        // by item: shows though the turn is folded
}

// hiddenSet is which items a folded turn hides, by index (nil: none).
type hiddenSet []bool

func (h hiddenSet) has(i int) bool { return i < len(h) && h[i] }

// turnsOf are the turns of items that fold (not one running), and the items
// a folded one hides. It runs at each change of the conversation, so it
// keeps to two slices as long as the items, not a map of them.
func turnsOf(items []client.Item, open func(key string) bool, waiting map[string]bool, busy bool) (map[int]*turn, hiddenSet) {
	var starts []int
	for i := range items {
		if startsTurn(&items[i]) {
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
		t := &turn{head: starts[n], end: starts[n+1], keep: keep}
		kept(items, t, waiting)
		if t.end <= t.head+1 || !slices.Contains(keep[t.head+1:t.end], false) {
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
		heads[t.head] = t
		if !open(t.key) {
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

// kept marks in the turn's keep the items that show when it is folded: its
// last reply, what the person sent meanwhile, its errors, its steps that failed or still run, its
// deliverables and the approvals still waiting (the person's or an
// agent's).
func kept(items []client.Item, t *turn, waiting map[string]bool) {
	for i := t.end - 1; i > t.head; i-- {
		if items[i].Kind == "agent" && items[i].Text != "" {
			t.keep[i] = true
			break
		}
	}
	for i := t.head + 1; i < t.end; i++ {
		it := &items[i]
		switch {
		case it.Kind == "agent" && substantial(it.Text):
			// What it wrote at length on the way (findings, a report before
			// it waited for more) is said to the person: folding it away left
			// "the report is above" over nothing.
			t.keep[i] = true
		case it.Kind == "user":
			// What the person said while it worked is part of the
			// conversation, not of the work: folded away it looked lost.
			t.keep[i] = true
		case it.Kind == "error", it.Kind == "deliverable":
			t.keep[i] = true
		case it.Kind == "tool" && it.Tool != nil && it.Tool.Status != "completed":
			t.keep[i] = true // failed, or still running
		case it.Approval != "" && waiting[it.Approval]:
			t.keep[i] = true
		}
	}
}

// folds says whether item i of the turn is folded away with it.
func (t *turn) folds(i int) bool { return !t.keep[i] }

// words are a folded turn's: how long it worked, in how many steps.
func (t *turn) words() string {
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
	return label
}

// turnLine is a folded turn's line: how long it worked, and a chevron that
// opens it (or, open, folds it again).
func (cv *convo) turnLine(key string) {
	k := nui.Tok()
	open := cv.opened(key)
	last := ""
	label := ui.NewMemo(func() string {
		if t := cv.tl.Get().turns[key]; t != nil {
			last = t.words()
		}
		return last
	})
	row, h, fs := ui.Row(), s.Of(s.Padding(2, 8), s.Margin(0, -8)), float32(nui.FSSm)
	if cv.p.Phone {
		row.Style(s.Margin(-8, 0))
		h, fs = s.Height(nui.PhoneTap), 14
	}
	row.Children(func() {
		ui.ButtonBase().Style(s.Gap(4), h, s.Radius(nui.RBtn), s.Shrink(1), s.MinWidth(0), s.Hover(s.Background(k.Hover))).Label(label).Expanded(open).
			OnClick(func() { cv.toggle(key) }).Children(func() {
			ui.Text(label).Style(s.FontSize(fs), s.TextColor(k.Text3), s.SingleLine(true), s.Shrink(1))
			chevron("chevron.right", 11, 90, open)
		})
	})
}
