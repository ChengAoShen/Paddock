package session

import (
	"context"
	"strconv"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/approvals"
)

// Between the conversation and the composer, each taking no room when it
// has nothing to show: the approvals waiting for the person (answered
// there, wherever the conversation is scrolled; the conversation keeps a
// line of record), the agent's plan, the messages queued for the next
// turn, and the work strip (the working line with Stop, the goal).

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
			// The first waiting gets its line; the others are counted, and
			// come after it.
			if len(aps) > 0 {
				approvalStrip(c.Key("ap"+aps[0].ID), p, st, w, aps[0], len(aps)-1)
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

// waitingHere are the approvals of this session still to answer.
func waitingHere(d *client.SessionDetail, w *client.Workspace) []client.Approval {
	if w == nil {
		return nil
	}
	id := d.Agent.ID
	return approvals.Waiting(w, func(ap client.Approval) bool { return ap.SessionID == id })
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

// approvalStrip is an approval waiting, in one line: what it asks, Deny
// and Allow once, and a chevron that opens its whole card here (the diff,
// Always allow, a reason to deny). A question, or a change of mode, has
// more to choose from than a line holds: Answer opens its card.
func approvalStrip(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, ap client.Approval, more int) {
	k := nui.Tok(c)
	box := stripBox(c).BorderColor(k.Orange.Alpha(.6)).Label(nui.T("Waiting for your approval"))
	if ap.Danger {
		box.BorderColor(k.Red.Alpha(.5))
	}
	open := st.apOpen == ap.ID
	may := nui.Can(w, "approve")
	box.Children(func() {
		stripRow(c).Children(func() {
			nui.Icon(c, "checkmark.shield", 14).TextColor(k.OrangeFG)
			title := ap.Title
			if ap.Command != "" && ap.Kind == "execute" {
				title = ap.Command
			}
			ui.Text(c, title).FontSize(nui.FSSm).FontWeight(500).TextColor(k.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(title)
			if more > 0 {
				nui.Faint(c, nui.T("+{0} more waiting", more)).Shrink(0)
			}
			if !may && !open {
				return
			}
			choices := ap.Kind == "question" || ap.Kind == "mode" || ap.Kind == "continue" || ap.Kind == "workflow_limit"
			if may && choices && !open {
				if nui.Btn(c, nui.T("Answer"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					st.apOpen = ap.ID
				}
				return
			}
			if may && !open {
				if nui.Btn(c, nui.T("Deny"), "", nui.BtnDefault, nui.BtnSm).Shrink(0).Clicked() {
					approvals.AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "reject_once"})
				}
				if nui.Btn(c, nui.T("Allow once"), "", nui.BtnPrimary, nui.BtnSm).Shrink(0).Clicked() {
					approvals.AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once"})
				}
			}
			icon, label := "chevron.up", nui.T("More choices")
			if open {
				icon, label = "chevron.down", nui.T("Fewer choices")
			}
			if nui.IconBtn(c, icon, label, 12).Clicked() {
				st.apOpen = ""
				if !open {
					st.apOpen = ap.ID
				}
			}
		})
		if open {
			ui.Column(c).Padding(0, 6, 6, 6).Children(func() { approvals.Item(c, p, w, ap) })
		}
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
