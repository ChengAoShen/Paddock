package session

import (
	"cmp"
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// Suggestions are recorded before the reply that explains them.
func secretaryCardsByReply(items []client.Item, cards []client.SecretaryAction) map[string][]client.SecretaryAction {
	out := map[string][]client.SecretaryAction{}
	for _, card := range cards {
		created := card.Created
		for _, item := range items {
			if item.Tool == nil || !strings.Contains(item.Tool.Output, card.ID) {
				continue
			}
			if name, ok := paddockTool(item.Tool.Title); ok && (name == "suggest" || name == "suggest_action") {
				created = item.Time
				break
			}
		}
		for _, item := range items {
			if item.Kind == "agent" && !item.Time.Before(created) {
				out[item.ID] = append(out[item.ID], card)
				break
			}
		}
	}
	return out
}

var secretaryOutcomeLabels = map[string]string{
	"allow": "Suggestion approved", "reject": "Suggestion denied", "message": "Sent a message",
	"stop": "Stopped an agent", "resume": "Resumed an agent", "open": "Opened conversation",
}

// outcome is what became of a card of the secretary's here: what was done,
// "…" while it is; "" untouched.
func (st *state) outcome(id string) string { return st.outcomes.Get()[id] }

func (st *state) setOutcome(id, status string) {
	st.outcomes.Update(func(m map[string]string) map[string]string {
		m = maps.Clone(m)
		if status == "" {
			delete(m, id)
		} else {
			m[id] = status
		}
		return m
	})
}

// secretaryActionCard is a suggestion of the secretary's under the reply
// that explains it, with what does it.
func (cv *convo) secretaryActionCard(card client.SecretaryAction) {
	k, p := nui.Tok(), cv.p
	text := func(t string, col s.Color) { ui.Text(t).Style(s.FontSize(nui.FSSm), s.TextColor(col)) }
	status := func() string { return cmp.Or(secretaryOutcomeLabels[card.Outcome], cv.st.outcome(card.ID)) }
	button := func(label string, click func()) {
		b := nui.Btn(nui.T(label), "", nui.BtnDefault, nui.BtnSm).OnClick(click)
		if p.Phone {
			b.Style(s.Height(44), s.MinWidth(44))
		}
	}
	kit.Well(ui.Column().Style(s.Gap(7), s.Padding(10, 12), s.Align(s.Start)), nui.RTile).Children(func() {
		if card.Target != "" {
			ui.Text(card.Target).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.MaxLines(1))
		}
		text(card.Reason, k.Text2)
		if card.Text != "" {
			text(card.Text, k.Text)
		}
		ui.Show(func() bool { return status() != "" }, func() {
			ui.Text(func() string { return nui.T(status()) }).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
		}, func() {
			switch card.Action {
			case "approval":
				cv.secretaryApproval(card, button)
			case "open":
				button("Open conversation", func() {
					if cv.full {
						cv.runSecretary(card, "open", func(context.Context, client.Source) error { return nil })
					}
					p.Go("/session/" + card.Session)
				})
			case "message":
				if cv.full {
					button("Send a message", func() {
						cv.runSecretary(card, "message", func(ctx context.Context, src client.Source) error {
							return src.Prompt(ctx, card.Session, client.PromptInput{Text: card.Text, ID: card.ID})
						})
					})
				}
			case "stop", "resume":
				if cv.full {
					cv.secretaryControl(card, button)
				}
			}
		})
	})
}

// secretaryControl stops or resumes an agent, unless it did already.
func (cv *convo) secretaryControl(card client.SecretaryAction, button func(string, func())) {
	label, action, over := "Stop", "cancel", "Agent already stopped"
	if card.Action == "resume" {
		label, action, over = "Resume", "resume", "Agent already active"
	}
	done := nui.Pick(cv.p, func(w *client.Workspace) bool {
		a, ok := agentOf(w, card.Session)
		stopped := a.Status == client.StatusStopped
		return ok && (card.Action == "stop" && stopped || card.Action == "resume" && !stopped && a.Status != client.StatusError)
	})
	ui.Show(done, func() { ui.Text(nui.T(over)).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2)) }, func() {
		button(label, func() {
			cv.runSecretary(card, card.Action, func(ctx context.Context, src client.Source) error { return src.Control(ctx, card.Session, action) })
		})
	})
}

// secretaryApproval answers the approvals a card is about, those still
// waiting.
func (cv *convo) secretaryApproval(card client.SecretaryAction, button func(string, func())) {
	k := nui.Tok()
	text := func(t string, col s.Color) { ui.Text(t).Style(s.FontSize(nui.FSSm), s.TextColor(col)) }
	left := nui.PickList(cv.p, func(w *client.Workspace) []client.Approval {
		var out []client.Approval
		if w != nil {
			for _, ap := range w.Approvals {
				if slices.Contains(card.ApprovalIDs, ap.ID) {
					out = append(out, ap)
				}
			}
		}
		return out
	})
	ui.DynamicOnFunc(left.Get, func(aps []client.Approval) {
		if len(aps) == 0 {
			text(nui.T("Approvals already answered"), k.Text2)
			return
		}
		var ids []string
		for _, ap := range aps {
			ids = append(ids, ap.ID)
			text(ap.Agent+" · "+ap.Title, k.Text)
			if ap.Command != "" && ap.Command != ap.Title {
				text(ap.Command, k.Text)
			}
		}
		if n := len(card.ApprovalIDs) - len(ids); n > 0 {
			text(nui.T("{0} approvals already answered", n), k.Text2)
		}
		if card.Decision == "reject" {
			text(nui.T("Suggested denial"), k.Text2)
		} else {
			text(nui.T("Suggested approval"), k.Text2)
		}
		if !cv.full {
			return
		}
		answer := func(decision, status string) func() {
			return func() {
				cv.runSecretary(card, status, func(ctx context.Context, src client.Source) error {
					if ap, ok := src.(client.SessionAPI); ok && len(ids) > 1 {
						return ap.AnswerBatch(ctx, ids, decision)
					}
					for _, id := range ids {
						if err := src.Answer(ctx, id, decision); err != nil {
							return err
						}
					}
					return nil
				})
			}
		}
		ui.Row().Style(s.Gap(8)).Children(func() {
			button("Allow once", answer("allow_once", "allow"))
			button("Deny", answer("reject_once", "reject"))
		})
	}, func(a, b []client.Approval) bool { return reflect.DeepEqual(a, b) })
}

// runSecretary does a card's action once, and tells the Hub how it went.
func (cv *convo) runSecretary(card client.SecretaryAction, outcome string, act func(context.Context, client.Source) error) {
	st, app := cv.st, cv.app
	if st.outcomes.Peek()[card.ID] != "" {
		return
	}
	st.setOutcome(card.ID, "Applying suggestion…")
	acted := false
	app.DoErr(func(ctx context.Context, src client.Source) error {
		if err := act(ctx, src); err != nil {
			return err
		}
		acted = true
		if rec, ok := src.(client.WorkspaceAPI); ok {
			return rec.CompleteSecretaryAction(ctx, card.ID, outcome)
		}
		return nil
	}, func(err error) {
		if !acted {
			st.setOutcome(card.ID, "")
			return
		}
		st.setOutcome(card.ID, secretaryOutcomeLabels[outcome])
		if err == nil && card.Session != "" {
			app.Reload("session:" + card.Session)
		}
	})
}
