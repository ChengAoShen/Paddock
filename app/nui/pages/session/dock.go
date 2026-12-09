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
// the messages queued for the next turn, and the work strip (the working
// line with Stop, the goal).

// dock is the strips.
func dock(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace, items []client.Item) {
	aps := waitingHere(d, w)
	working := d.Busy || d.Agent.Status == client.StatusRunning
	if len(aps) == 0 && len(d.Plan) == 0 && len(d.Queue) == 0 && !working && d.Goal == nil {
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
			if len(d.Queue) > 0 {
				queueTray(c, p, st, d, full)
			}
			if working || d.Goal != nil {
				workStrip(c, p, st, d, items, working, full)
			}
		})
	})
}

// waitingHere are the approvals still to answer of this session, then,
// on a lead's, of the other agents of its team.
func waitingHere(d *client.SessionDetail, w *client.Workspace) []client.Approval {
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
	aps := approvals.Waiting(w, func(ap client.Approval) bool { return team[ap.SessionID] })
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
// conversation (another agent's: its conversation opens, or takes the
// focus, and goes there). It is answered on the card, not here.
func approvalStrip(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, ap client.Approval, more int) {
	k := nui.Tok(c)
	title := ap.Title
	if ap.Command != "" && ap.Kind == "execute" {
		title = ap.Command
	}
	text := nui.T("Waiting for your approval: {0}", title)
	if more > 0 {
		text += " · " + nui.T("{0} more", more)
	}
	other := ap.SessionID != d.Agent.ID
	tip := text
	if other && ap.Agent != "" {
		tip = ap.Agent + " · " + text
	}
	stripBox(c).BorderColor(k.Orange.Alpha(.6)).Label(nui.T("Waiting for your approval")).Children(func() {
		stripRow(c).Children(func() {
			nui.Icon(c, "checkmark.shield", 13).TextColor(k.OrangeFG)
			ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(tip)
			if nui.Btn(c, nui.T("Show it"), "", nui.BtnDefault, nui.BtnSm).Shrink(0).Tooltip(nui.T("Go to its card")).Clicked() {
				if !other {
					st.apGo = ap.ID
					return
				}
				stateOf(ap.SessionID).apGo = ap.ID
				if p.Phone {
					p.App.Go("/session/" + ap.SessionID)
				} else {
					openBeside(p.App, ap.SessionID) // columns.go: or focuses its column
				}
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

// workStrip is the working line with Stop, and the goal with its round
// and its own buttons (background.go has the goal's dialogs).
func workStrip(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, items []client.Item, working, full bool) {
	k := nui.Tok(c)
	stripBox(c).Label(nui.T("Work")).Children(func() {
		if working {
			stripRow(c).Children(func() {
				workLine(c, st, items)
				if full {
					b := nui.Btn(c, nui.T("Stop"), "stop", nui.BtnGhost, nui.BtnSm).Shrink(0).Tooltip(nui.T("Stop") + " (Esc)")
					if b.Clicked() {
						control(p, d.Agent.ID, "cancel")
					}
				}
			})
		}
		if d.Goal != nil {
			if working {
				ui.Box(c).Height(1).Margin(0, 12).Background(k.Hairline)
			}
			goalRow(c, p, st, d, full)
		}
	})
}

// queueTray is the messages waiting for their turn, a line each: the
// first few, then how many more. Each can be sent now (into the running
// turn when the agent takes that, else the turn stops for it), moved,
// taken back into the composer to change (Edit, when the draft is empty)
// or taken back for good. Paused (the turn was stopped), its head says so
// with Resume.
func queueTray(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, full bool) {
	k := nui.Tok(c)
	q := d.Queue
	id := d.Agent.ID
	stripBox(c).Label(nui.T("Queued")).Padding(2, 0).Children(func() {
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
					queueDo(p, id, func(ctx context.Context, qo client.QueueOps) error { return qo.ResumeQueue(ctx, id) }, nil)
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
	})
}
