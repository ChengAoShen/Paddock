package session

import (
	"cmp"
	"reflect"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/approvals"
)

// waitingHere are the approvals still to answer of this session, then,
// on a lead's, of the other agents of its team.
func waitingHere(a *nui.App, d *client.SessionDetail, w *client.Workspace) []client.Approval {
	if w == nil {
		return nil
	}
	id := d.Agent.ID
	team := map[string]bool{id: true}
	// The lead's line counts its teammates' approvals too; a member's
	// only its own (in columns, the team's line showed on every column).
	if d.Agent.Role == client.RoleLead {
		for _, a := range d.Team {
			team[a.ID] = true
		}
	}
	aps := approvals.Waiting(a, w, func(ap client.Approval) bool { return team[ap.SessionID] })
	slices.SortStableFunc(aps, func(a, b client.Approval) int {
		return cmp.Compare(boolInt(a.SessionID != id), boolInt(b.SessionID != id))
	})
	return aps
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// stripBox is a strip's material: frosted, rounded, as wide as the
// conversation's column.
func stripBox() ui.Element { return kit.Frost(ui.Column().Style(s.Width(s.Fill)), 12) }

// stripRow is one line of a strip.
func stripRow() ui.Element {
	return ui.Row().Style(s.MinHeight(34), s.Gap(8), s.Padding(2, 6, 2, 12), s.Align(s.Center), s.MinWidth(0))
}

// planLine is a plan in a line, "Plan 3/4 · the item in progress".
func planLine(plan []client.PlanEntry) string {
	done, now := 0, ""
	for _, e := range plan {
		switch e.Status {
		case "completed":
			done++
		case "in_progress":
			now = cmp.Or(now, e.Content)
		}
	}
	text := nui.T("Plan {0}/{1}", done, len(plan))
	if now != "" {
		text += " · " + now
	}
	return text
}

// plan is the agent's plan, followed.
func (cv *convo) plan() *ui.Memo[[]client.PlanEntry] {
	return readsList(cv, func(d *client.SessionDetail) []client.PlanEntry { return d.Plan })
}

// planStrip is the agent's plan in a line, "Plan 3/4 · the item in
// progress"; a click opens its list, the items done struck through.
func planStrip(st *state, plan *ui.Memo[[]client.PlanEntry]) {
	k := nui.Tok()
	head := func() string { return planLine(plan.Get()) }
	stripBox().Label(nui.T("Plan")).Children(func() {
		ui.ButtonBase().Style(s.MinHeight(30), s.Gap(8), s.Padding(2, 12), s.Justify(s.Start), s.MinWidth(0)).Expanded(st.planOpen).Label(head).
			OnClick(func() { st.planOpen.Set(!st.planOpen.Peek()) }).Children(func() {
			nui.Icon("list.bullet", 13).Style(s.TextColor(k.Text3))
			stripText(head)
			chevron("chevron.up", 11, 180, st.planOpen.Get)
		})
		ui.Show(st.planOpen, func() {
			ui.Column().Style(s.Padding(0, 12, 8, 12)).Children(func() { planList(plan) })
		})
	})
}

// planList is a plan's items, those done struck through.
func planList(plan *ui.Memo[[]client.PlanEntry]) {
	k := nui.Tok()
	type entry struct {
		client.PlanEntry
		i int
	}
	ui.Column().Style(s.Gap(4)).Children(func() {
		ui.For(func() []entry {
			var l []entry
			for i, e := range plan.Get() {
				l = append(l, entry{e, i})
			}
			return l
		}, func(e entry) int { return e.i }, func(e entry) {
			icon, col := "circle", k.Text3
			switch e.Status {
			case "completed":
				icon, col = "check", k.GreenFG
			case "in_progress":
				icon, col = "chevron.right", k.AccentInk
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
				ui.Box().Style(s.Width(14), s.NoShrink(true), s.Padding(3, 0, 0, 0), s.TextColor(col)).Children(func() { nui.Icon(icon, 12) })
				ui.Text(e.Content).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.Grow(1), s.MinWidth(0),
					s.When(e.Status == "completed", s.TextColor(k.Text3), s.Strikethrough(true)))
			})
		})
	})
}

// dock is a computer's strips between the conversation and the composer (a
// phone's: phoneDock).
func (cv *convo) dock() {
	st, d := cv.st, cv.d
	aps := nui.PickList(cv.p, func(w *client.Workspace) []client.Approval { return waitingHere(cv.app, d(), w) })
	// The card says it while it is in view; the line is for what is not.
	away := ui.NewMemoFunc(func() []client.Approval {
		seen := cv.cards.Get()
		return slices.DeleteFunc(slices.Clone(aps.Get()), func(ap client.Approval) bool { return seen[ap.ID] })
	}, func(a, b []client.Approval) bool { return reflect.DeepEqual(a, b) })
	cv.approvalSheet()
	// The queue and the working line are the composer's, when it shows.
	own := !cv.composes()
	waits := func() bool { return len(away.Get()) > 0 }
	plan := func() bool { return len(d().Plan) > 0 }
	queue := func() bool { return own && len(cv.waiting()) > 0 }
	works := func() bool { return own && (turnRuns(d()) || bgRuns(d())) }
	goal := func() bool { return d().Goal != nil }
	ui.Show(func() bool { return waits() || plan() || queue() || works() || goal() }, func() {
		ui.Column().Style(s.NoShrink(true), s.Padding(6, 24, 0, 24), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(colW), s.Gap(6)).Children(func() {
				ui.Show(waits, func() { cv.approvalStrip(away) })
				ui.Show(plan, func() {
					planStrip(st, cv.plan())
				})
				ui.Show(queue, func() { stripBox().Label(nui.T("Queued")).Style(s.Padding(2, 0)).Children(cv.queueLines) })
				ui.Show(works, cv.workFallback) // worknow.go
				ui.Show(goal, func() { stripBox().Label(nui.T("Goal")).Children(cv.goalRow) })
			})
		})
	})
}

// stripText is a strip's words, cut to a line, with all of them in its tip.
func stripText(text func() string) {
	ui.Text(text).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Tooltip(text)
}

// approvalStrip points to the approval waiting first of those not in view,
// in one line: what it asks, how many more wait, and Show, which goes to its
// card in the conversation (another agent's: its card opens on a sheet, to
// allow or deny there). It is answered on the card, not on the strip.
func (cv *convo) approvalStrip(aps *ui.Memo[[]client.Approval]) {
	k := nui.Tok()
	var last client.Approval
	first := func() client.Approval {
		if l := aps.Get(); len(l) > 0 {
			last = l[0]
		}
		return last
	}
	stripBox().Style(s.BorderColor(k.Orange.Alpha(.6))).Label(nui.T("Waiting for your approval")).Children(func() {
		stripRow().Children(func() {
			nui.Icon("checkmark.shield", 13).Style(s.TextColor(k.OrangeFG))
			stripText(func() string { return approvalLine(first(), cv.id, len(aps.Get())-1) })
			nui.Btn(nui.T("Show it"), "", nui.BtnDefault, nui.BtnSm).Style(s.NoShrink(true)).Tooltip(nui.T("Go to its card")).OnClick(func() { cv.showApproval(first().ID) })
		})
	})
}

// approvalLine is what the strip says of the approval ap, more waiting
// besides, in conversation id.
func approvalLine(ap client.Approval, id string, more int) string {
	title := ap.Title
	if ap.Command != "" && ap.Kind == "execute" {
		title = ap.Command
	}
	text := nui.T("Waiting for your approval: {0}", title)
	if ap.SessionID != id && ap.Agent != "" {
		// On a lead's pane: whose request it is.
		text = nui.T("{0} is waiting for your approval: {1}", ap.Agent, title)
	}
	if ap.Escalated {
		text += " · " + nui.T("passed on to you")
	}
	if more > 0 {
		text += " · " + nui.T("{0} more", more)
	}
	return text
}

// showApproval goes to the card of approval id; one whose card is not in the
// conversation (a teammate's, not loaded, or none) is answered on a sheet,
// never a Show that does nothing.
func (cv *convo) showApproval(id string) {
	if cv.p.Phone {
		cv.showNeed(id)
		return
	}
	for _, it := range cv.tl.Peek().items {
		if it.Approval == id && cv.show(it.ID) {
			return
		}
	}
	cv.st.approval.Set(id)
}

// approvalSheet is an approval's card on a sheet over the conversation, with
// the conversation it belongs to a button away. It goes by itself when the
// approval is answered (by anyone) or has timed out: it is no longer among
// the waiting.
func (cv *convo) approvalSheet() {
	at := cv.st.approval
	ap := nui.PickList(cv.p, func(w *client.Workspace) client.Approval {
		if id := at.Get(); id != "" && w != nil {
			for _, x := range approvals.Waiting(cv.app, w, nil) {
				if x.ID == id {
					return x
				}
			}
		}
		return client.Approval{}
	})
	open := ui.NewSignal(false)
	ui.Watch(func() string { return ap.Get().ID }, func(id, _ string) {
		open.Set(id != "")
		if id == "" {
			at.Set("")
		}
	})
	ui.Watch(open.Get, func(on, was bool) {
		if was && !on {
			at.Set("")
		}
	})
	nui.Modal(open, func() string { return cmp.Or(ap.Get().Agent, nui.T("Approval")) }, 520, func(done func()) {
		x := ap.Peek()
		approvals.Item(cv.p, x)
		if x.SessionID != cv.id {
			nui.Btn(nui.T("Open its conversation"), "", nui.BtnGhost, nui.BtnSm).OnClick(func() {
				done()
				cv.app.Go("/session/" + x.SessionID)
			})
		}
	}, nil)
}
