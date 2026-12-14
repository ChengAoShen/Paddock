package session

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/approvals"
)

// Between the conversation and the composer, each taking no room when it
// has nothing to show: a line pointing to the approvals waiting for the
// person (answered on their cards in the conversation), the agent's plan,
// and the goal. The messages queued sit on the composer's top edge, the
// working line and Stop in its bottom row (worknow.go); without a
// composer they are strips here.

// dock is the strips.
func dock(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	aps := waitingHere(p.App, d, w)
	approvalSheet(c, p, st, d, w)
	// The queue and the working line are the composer's, when it shows.
	own := !composerShown(d, w)
	queue := own && len(d.Queue) > 0
	working := own && (d.Busy || d.Agent.Status == client.StatusRunning || bgRuns(d))
	if len(aps) == 0 && len(d.Plan) == 0 && !queue && !working && d.Goal == nil {
		return
	}
	pad := float32(24)
	if p.Phone {
		pad = 12
	}
	full := nui.Can(w, "full")
	ui.Column(c).Shrink(0).Padding(6, pad, 0, pad).AlignItems(ui.Center).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(760).Gap(6).Children(func() {
			// The first waiting gets its line; the others are counted.
			if len(aps) > 0 {
				approvalStrip(c.Key("ap"+aps[0].ID), p, st, d, aps[0], len(aps)-1)
			}
			if len(d.Plan) > 0 {
				planStrip(c, st, d.Plan)
			}
			if queue {
				queueTray(c, p, st, d, full)
			}
			if working {
				workFallback(c, st, d) // worknow.go
			}
			if d.Goal != nil {
				stripBox(c).Label(nui.T("Goal")).Children(func() { goalRow(c, p, st, d, full) })
			}
		})
	})
}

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
func stripBox(c *ui.Context) ui.Element {
	k := nui.Tok(c)
	return ui.Column(c).FillWidth().Radius(12).Background(k.FrostBG).Border(1, k.FrostBorder)
}

// stripRow is one line of a strip.
func stripRow(c *ui.Context) ui.Element {
	return ui.Row(c).MinHeight(34).Gap(8).Padding(2, 6, 2, 12).AlignItems(ui.Center).MinWidth(0)
}

// approvalStrip points to the approval waiting first, in one line: what
// it asks, how many more wait, and Show, which goes to its card in the
// conversation (another agent's: its card opens on a sheet, to allow or
// deny there). It is answered on the card, not on the strip.
func approvalStrip(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, ap client.Approval, more int) {
	k := nui.Tok(c)
	title := ap.Title
	if ap.Command != "" && ap.Kind == "execute" {
		title = ap.Command
	}
	other := ap.SessionID != d.Agent.ID
	text := nui.T("Waiting for your approval: {0}", title)
	if other && ap.Agent != "" {
		// On a lead's pane: whose request it is.
		text = nui.T("{0} is waiting for your approval: {1}", ap.Agent, title)
	}
	if ap.Escalated {
		text += " · " + nui.T("passed on to you")
	}
	if more > 0 {
		text += " · " + nui.T("{0} more", more)
	}
	tip := text
	stripBox(c).BorderColor(k.Orange.Alpha(.6)).Label(nui.T("Waiting for your approval")).Children(func() {
		stripRow(c).Children(func() {
			nui.Icon(c, "checkmark.shield", 13).TextColor(k.OrangeFG)
			ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(tip)
			if nui.Btn(c, nui.T("Show it"), "", nui.BtnDefault, nui.BtnSm).Shrink(0).Tooltip(nui.T("Go to its card")).Clicked() {
				if !other {
					st.apGo = ap.ID // scrolls to its card and marks it
					return
				}
				st.apSheet = ap.ID // a teammate's: its card on a sheet
			}
		})
	})
}

// planStrip is the agent's plan in a line, "Plan 3/4 · the item in
// progress"; a click opens its list, the items done struck through.
func planStrip(c *ui.Context, st *state, plan []client.PlanEntry) {
	k := nui.Tok(c)
	done, now := 0, ""
	for _, e := range plan {
		switch e.Status {
		case "completed":
			done++
		case "in_progress":
			if now == "" {
				now = e.Content
			}
		}
	}
	head := nui.T("Plan {0}/{1}", done, len(plan))
	if now != "" {
		head += " · " + now
	}
	stripBox(c).Label(nui.T("Plan")).Children(func() {
		b := ui.ButtonBase(c).MinHeight(30).Gap(8).Padding(2, 12).Justify(ui.Start).MinWidth(0).Expanded(st.planOpen).Label(head)
		if b.Clicked() {
			st.planOpen = !st.planOpen
		}
		b.Children(func() {
			nui.Icon(c, "list.bullet", 13).TextColor(k.Text3)
			ui.Text(c, head).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(head)
			icon := "chevron.up"
			if st.planOpen {
				icon = "chevron.down"
			}
			nui.Icon(c, icon, 11).TextColor(k.Text3)
		})
		if !st.planOpen {
			return
		}
		ui.Column(c).Gap(4).Padding(0, 12, 8, 12).Children(func() {
			for i, e := range plan {
				ui.Row(c.Key(i)).Gap(6).AlignItems(ui.Start).Children(func() {
					icon, col := "circle", k.Text3
					switch e.Status {
					case "completed":
						icon, col = "check", k.GreenFG
					case "in_progress":
						icon, col = "chevron.right", k.AccentInk
					}
					ui.Box(c).Width(14).Shrink(0).PaddingTop(3).TextColor(col).Children(func() { nui.Icon(c, icon, 12) })
					t := ui.Text(c, e.Content).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0)
					if e.Status == "completed" {
						t.TextColor(k.Text3).Strikethrough()
					}
				})
			}
		})
	})
}

// queueTray is the messages waiting for their turn, a line each: the
// first few, then how many more. Each can be sent now (into the running
// turn when the agent takes that, else the turn stops for it), moved,
// taken back into the composer to change (Edit, when the draft is empty)
// or taken back for good. Paused (the turn was stopped), its head says so
// with Resume.
func queueTray(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, full bool) {
	stripBox(c).Label(nui.T("Queued")).Padding(2, 0).Children(func() { queueLines(c, p, st, d, full) })
}

// queueLines are the queue tray's lines: its head, then a line a message.
func queueLines(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, full bool) {
	k := nui.Tok(c)
	q := d.Queue
	id := d.Agent.ID
	{
		stripRow(c).MinHeight(26).Children(func() {
			paused := d.QueuePaused && !(d.SignIn != nil && d.SignIn.Held)
			icon, head := "clock", nui.T("Queued")
			if paused {
				icon, head = "pause", nui.T("Queue paused")
			}
			nui.Icon(c, icon, 12).TextColor(k.Text3)
			nui.Faint(c, head).Shrink(0)
			if len(q) > 1 {
				nui.Faint(c, "· "+strconv.Itoa(len(q))).Shrink(0)
			}
			ui.Spacer(c)
			if paused && full {
				b := nui.Btn(c, nui.T("Resume queue"), "", nui.BtnGhost, nui.BtnXs)
				if p.Phone {
					b.MinHeight(44)
				}
				if b.Clicked() {
					queueDo(p, id, func(ctx context.Context, qo client.SessionAPI) error { return qo.ResumeQueue(ctx, id) }, nil)
				}
			}
		})
		for i := range q {
			if i == maxQueued {
				stripRow(c).MinHeight(24).Children(func() { nui.Faint(c, nui.T("+{0} more queued", len(q)-maxQueued)) })
				break
			}
			queuedLine(c.Key("q"+q[i].ID), p, st, d, &q[i], i, len(q), full)
		}
	}
}

// approvalSheet is an approval's card on a sheet over the conversation,
// with the conversation it belongs to a button away. It goes by itself
// when the approval is answered (by anyone) or has timed out: it is no
// longer among the waiting.
func approvalSheet(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	if st.apSheet == "" || w == nil {
		return
	}
	var ap *client.Approval
	for _, x := range approvals.Waiting(p.App, w, nil) {
		if x.ID == st.apSheet {
			x := x
			ap = &x
		}
	}
	if ap == nil {
		st.apSheet = ""
		return
	}
	title := nui.T("Approval")
	if ap.Agent != "" {
		title = ap.Agent
	}
	open := true
	nui.SheetDialog(c.Key("apsheet"), &open, title, 520, func() {
		ui.Column(c).Gap(10).Children(func() {
			approvals.Item(c, p, w, *ap)
			if ap.SessionID != d.Agent.ID {
				if nui.Btn(c, nui.T("Open its conversation"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
					st.apSheet = ""
					p.App.Go("/session/" + ap.SessionID)
				}
			}
		})
	}, nil)
	if !open {
		st.apSheet = ""
	}
}
