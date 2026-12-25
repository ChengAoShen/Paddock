package session

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// conversation is the timeline and, under it, the strips and the composer.
// The timeline is a virtualized list keyed by item, which follows its end
// as replies stream in until the person scrolls up, and keeps its place as
// older items load above.
func (cv *convo) conversation() {
	ui.Show(cv.st.find.open, cv.findBar)
	phone, pad := cv.p.Phone, float32(24)
	if phone {
		pad = 16
	}
	box := ui.Box().Style(s.Grow(1), s.MinHeight(0))
	// Jump to latest floats at the bottom right: where the column has no
	// room beside it, the list keeps a margin for it, so that it never lies
	// over text.
	size := box.Size()
	tight := ui.NewMemo(func() bool { w := size.Get().Width; return !phone && w > 0 && w < colW+2*(pad+40) })
	box.Children(func() {
		cv.timelineList(box, func() s.Edges {
			right := pad
			if tight.Get() {
				right = pad + 28
			}
			return s.Pad(pad, right, 8, pad)
		})
		ui.Show(func() bool { return !phone && !cv.list.AtEnd() && len(cv.tl.Get().rows) > 4 }, func() { // a phone's is over the composer (phoneDock)
			nui.Glass(ui.ButtonBase()).Style(s.Position(s.Absolute), s.Bottom(12), s.Right(func() float32 {
				if tight.Get() {
					return 6
				}
				return 24
			}), s.Width(32), s.Height(32), s.Radius(16), s.Align(s.Center), s.Justify(s.Center), s.TextColor(nui.Tok().Text2)).
				Label(nui.T("Jump to latest")).Tooltip(nui.T("Jump to latest")).
				Children(func() { nui.Icon("chevron.down", 16) }).OnClick(func() { cv.list.ScrollToEnd() })
		})
	})
	if phone {
		cv.phoneDock() // phone.go
	} else {
		cv.dock() // dock.go: approvals, plan, queue, goal
	}
	cv.composerView()
}

// colW is the conversation's column at its widest (.col760).
const colW = 760

// column is a row's place in the conversation's column.
func column(body func()) {
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(colW), s.Gap(16)).Children(body)
}

// timelineList is the list of rows, in box.
func (cv *convo) timelineList(box ui.Element, pad func() s.Edges) {
	rows := ui.NewMemoFunc(func() []row { return cv.tl.Get().rows }, slices.Equal[[]row])
	cv.list = ui.List(rows, func(r row) string { return r.key }, func(r row, _ ui.ListRow) { column(func() { cv.rowView(r) }) })
	place := ui.NewScrollState()
	nui.VerticalIn(box, cv.list.Element, place) // a gesture down over a wide table or code moves it
	cv.list.RowStyle(s.Align(s.Center)).FollowEnd().
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(pad), s.Gap(16), s.Justify(listJustify(cv.p.Phone))).Label(nui.T("Conversation"))
	cv.list.Selectable().CopyData(markdown.CopyData)
	cv.list.Children(cv.nothingYet)
	cv.follow()
	cv.keepPlace(rows)
	cv.olderAsNeeded(place)
	// What is asked to show (a match, an approval, a sub-agent's card).
	ui.Watch(cv.st.seek.Get, func(id, _ string) {
		if id != "" {
			cv.st.seek.Set("")
			cv.show(id)
		}
	})
}

// rowView is what a row of the list shows.
func (cv *convo) rowView(r row) {
	switch r.kind {
	case rowHanded:
		cv.handedLine(r.id)
	case rowOlder:
		cv.olderRow()
	case rowItem:
		cv.itemRow(r)
	case rowImageRun:
		cv.imageRunCard(r.key)
	case rowSecRun:
		cv.secRun(r.key)
	case rowStepRun:
		cv.stepRun(r.key)
	case rowRest:
		cv.splitInline("", true)
	case rowSignIn:
		cv.signInPanel()
	case rowAllow:
		cv.allowancePanel()
	case rowFiles:
		cv.turnFilesLine(r.key)
	case rowTurn:
		cv.turnLine(r.key)
	case rowSent:
		cv.sentBubble()
	case rowThinking:
		cv.thinkingRow()
	case rowPlanProp:
		cv.planRow(r.id)
	}
}

// nothingYet is what an empty conversation says: why the agent did not
// start, else that nothing was said.
func (cv *convo) nothingYet() {
	k := nui.Tok()
	why := reads(cv, func(d *client.SessionDetail) string { return startFailure(d.Agent) })
	ui.DynamicOn(why.Get, func(why string) {
		if why == "" {
			nui.Empty(nui.T("No messages yet"), nil) // the composer is right under it
			return
		}
		// it failed to start (or ended by itself) before saying anything:
		// why, not "send the first prompt", which waits for an agent that is
		// not there
		text, raw := nui.PlainError(why)
		kit.Fill(ui.Column().Style(s.Gap(6), s.Padding(8, 12)), k.RedBG, nui.RTile).Style(s.BorderWidth(1), s.BorderColor(k.Red.Alpha(.4))).Children(func() {
			ui.Text(nui.T("The agent did not start")).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.RedFG))
			ui.Text(text).Style(s.FontSize(nui.FSSm), s.TextColor(k.RedFG)).Tooltip(raw)
			ui.Text(nui.T("Send a message to start it again.")).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3))
		})
	})
}

// keepPlace keeps, past this view, the row at the top of the list, for the
// conversation to open again where it was; at its end it follows it.
func (cv *convo) keepPlace(rows *ui.Memo[[]row]) {
	if key := cv.st.place; key != "" {
		if i := slices.IndexFunc(ui.Untrack(rows.Get), func(r row) bool { return r.key == key }); i >= 0 {
			cv.list.HoldPlace()
			cv.list.ScrollTo(i, s.Start)
		}
	}
	shown := []row(nil)
	ui.Watch(func() int { shown = rows.Get(); return 0 }, func(int, int) {})
	atEnd := true
	ui.Watch(cv.list.AtEnd, func(on, _ bool) { atEnd = on })
	ui.OnCleanup(func() {
		cv.st.place = ""
		if first, _ := cv.list.Visible(); !atEnd && first < len(shown) {
			cv.st.place = shown[first].key
		}
	})
}

// show goes to item id of the conversation: the folds it is in open, its
// own too, and the list goes there. It says whether the item is there.
func (cv *convo) show(id string) bool {
	t := cv.tl.Peek()
	i, ok := t.at[id]
	if !ok {
		return false
	}
	for _, key := range t.inside[id] {
		cv.st.open.Add(key)
	}
	if foldable(&t.items[i]) {
		cv.st.open.Add(id)
	}
	ui.Flush() // the rows as they are with the folds open
	if j := slices.IndexFunc(cv.tl.Peek().rows, func(r row) bool { return r.kind == rowItem && r.id == id }); j >= 0 {
		cv.list.HoldPlace()
		cv.list.ScrollTo(j, s.Center)
	}
	return true
}

// toggle opens or closes a fold, keeping the list where it is (rather than
// following the end as the row grows).
func (cv *convo) toggle(key string) {
	cv.st.open.Toggle(key)
	if cv.list != nil {
		cv.list.HoldPlace()
	}
}

// opened says, followed, whether the fold of key is open.
func (cv *convo) opened(key string) func() bool { return func() bool { return cv.st.open.Has(key) } }

// listJustify is where a conversation shorter than its page sits: at its
// bottom, by the composer, on a desktop; at its top on a phone, where its
// first line came under a screenful of nothing (the Secretary's brief).
func listJustify(phone bool) s.Alignment {
	if phone {
		return s.Start
	}
	return s.End
}

// startFailure is why agent a failed to start or ended by itself, for a
// conversation with nothing else to show; "" when it did not.
func startFailure(a client.Agent) string {
	if a.Status != client.StatusError && a.Status != client.StatusStopped {
		return ""
	}
	return strings.TrimSpace(a.Error)
}
