package session

import (
	"context"
	"strings"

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

func secretaryActionCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, card client.SecretaryAction) {
	k := nui.Tok(c)
	kit.Well(c, ui.Column(c).Gap(7).Padding(10, 12), nui.RTile).Children(func() {
		if card.Target != "" {
			ui.Text(c, card.Target).FontSize(nui.FSSm).TextColor(k.Text).MaxLines(1)
		}
		ui.Text(c, card.Reason).FontSize(nui.FSSm).TextColor(k.Text2)
		if card.Text != "" {
			ui.Text(c, card.Text).FontSize(nui.FSSm).TextColor(k.Text)
		}
		status := st.secretaryOutcomes[card.ID]
		if saved := secretaryOutcomeLabels[card.Outcome]; saved != "" {
			status = saved
		}
		if status != "" {
			ui.Text(c, nui.T(status)).FontSize(nui.FSSm).TextColor(k.Text2)
			return
		}

		button := func(label string, kind nui.BtnKind, click func()) {
			b := nui.Btn(c, nui.T(label), "", kind, nui.BtnSm)
			if p.Phone {
				b.Height(44).MinWidth(44)
			}
			b.OnClick(click)
		}
		if card.Action == "approval" {
			secretaryApprovalCard(c, p, st, w, card, button)
			return
		}

		if card.Action == "open" {
			button("Open conversation", nui.BtnDefault, func() {
				if nui.Can(w, "full") {
					runSecretaryAction(p, st, card, "open", func(context.Context, client.Source) error { return nil })
				}
				p.Go("/session/" + card.Session)
			})
			return
		}
		if !nui.Can(w, "full") {
			return
		}
		switch card.Action {
		case "message":
			button("Send a message", nui.BtnDefault, func() {
				runSecretaryAction(p, st, card, "message", func(ctx context.Context, s client.Source) error {
					return s.Prompt(ctx, card.Session, client.PromptInput{Text: card.Text, ID: card.ID})
				})
			})
		case "stop", "resume":
			for _, agent := range w.Agents {
				if agent.ID != card.Session {
					continue
				}
				switch {
				case card.Action == "stop" && agent.Status == client.StatusStopped:
					ui.Text(c, nui.T("Agent already stopped")).FontSize(nui.FSSm).TextColor(k.Text2)
					return
				case card.Action == "resume" && agent.Status != client.StatusStopped && agent.Status != client.StatusError:
					ui.Text(c, nui.T("Agent already active")).FontSize(nui.FSSm).TextColor(k.Text2)
					return
				}
				break
			}
			label, action := "Stop", "cancel"
			if card.Action == "resume" {
				label, action = "Resume", "resume"
			}
			button(label, nui.BtnDefault, func() {
				runSecretaryAction(p, st, card, card.Action, func(ctx context.Context, s client.Source) error {
					return s.Control(ctx, card.Session, action)
				})
			})
		}
	})
}

func secretaryApprovalCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, card client.SecretaryAction, button func(string, nui.BtnKind, func())) {
	k := nui.Tok(c)
	var ids []string
	for _, ap := range w.Approvals {
		for _, id := range card.ApprovalIDs {
			if id == ap.ID {
				ids = append(ids, id)
				ui.Text(c, ap.Agent+" · "+ap.Title).FontSize(nui.FSSm).TextColor(k.Text)
				if ap.Command != "" && ap.Command != ap.Title {
					ui.Text(c, ap.Command).FontSize(nui.FSSm).TextColor(k.Text)
				}
			}
		}
	}
	if len(ids) == 0 {
		ui.Text(c, nui.T("Approvals already answered")).FontSize(nui.FSSm).TextColor(k.Text2)
		return
	}
	if answered := len(card.ApprovalIDs) - len(ids); answered > 0 {
		ui.Text(c, nui.T("{0} approvals already answered", answered)).FontSize(nui.FSSm).TextColor(k.Text2)
	}
	recommendation := "Suggested approval"
	if card.Decision == "reject" {
		recommendation = "Suggested denial"
	}
	ui.Text(c, nui.T(recommendation)).FontSize(nui.FSSm).TextColor(k.Text2)
	if !nui.Can(w, "full") {
		return
	}
	answer := func(decision, status string) func() {
		return func() {
			runSecretaryAction(p, st, card, status, func(ctx context.Context, s client.Source) error {
				if len(ids) == 1 {
					return s.Answer(ctx, ids[0], decision)
				}
				if ap, ok := s.(client.SessionAPI); ok {
					return ap.AnswerBatch(ctx, ids, decision)
				}
				for _, id := range ids {
					if err := s.Answer(ctx, id, decision); err != nil {
						return err
					}
				}
				return nil
			})
		}
	}
	ui.Row(c).Gap(8).Children(func() {
		button("Approve once", nui.BtnDefault, answer("allow_once", "allow"))
		button("Deny", nui.BtnDefault, answer("reject_once", "reject"))
	})
}

func setSecretaryOutcome(st *state, id, status string) {
	if st.secretaryOutcomes == nil {
		st.secretaryOutcomes = make(map[string]string)
	}
	st.secretaryOutcomes[id] = status
}

var secretaryOutcomeLabels = map[string]string{
	"allow": "Suggestion approved", "reject": "Suggestion denied", "message": "Sent a message",
	"stop": "Stopped an agent", "resume": "Resumed an agent", "open": "Opened conversation",
}

func runSecretaryAction(p *nui.Page, st *state, card client.SecretaryAction, outcome string, act func(context.Context, client.Source) error) {
	if st.secretaryOutcomes[card.ID] != "" {
		return
	}
	setSecretaryOutcome(st, card.ID, "Applying suggestion…")
	p.App.Do(func(ctx context.Context, s client.Source) error {
		err := act(ctx, s)
		if err != nil {
			p.App.Update(func() { delete(st.secretaryOutcomes, card.ID) })
			return err
		}
		if recorder, ok := s.(client.WorkspaceAPI); ok {
			if err := recorder.CompleteSecretaryAction(ctx, card.ID, outcome); err != nil {
				p.App.Update(func() { setSecretaryOutcome(st, card.ID, secretaryOutcomeLabels[outcome]) })
				return err
			}
		}
		return nil
	}, func() {
		setSecretaryOutcome(st, card.ID, secretaryOutcomeLabels[outcome])
		if card.Session != "" {
			p.App.Reload("session:" + card.Session)
		}
	})
}
