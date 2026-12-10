package session

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Suggestions are recorded before the reply that explains them.
func secretaryCardsByReply(items []client.Item, cards []client.SecretaryAction) map[string][]client.SecretaryAction {
	out := map[string][]client.SecretaryAction{}
	for _, card := range cards {
		for _, item := range items {
			if item.Kind == "agent" && !item.Time.Before(card.Created) {
				out[item.ID] = append(out[item.ID], card)
				break
			}
		}
	}
	return out
}

func secretaryActionCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, card client.SecretaryAction) {
	k := nui.Tok(c)
	ui.Column(c).Gap(7).Padding(10, 12).Radius(nui.RTile).Background(k.Well).Children(func() {
		if card.Target != "" {
			ui.Text(c, card.Target).FontSize(nui.FSSm).TextColor(k.Text).MaxLines(1)
		}
		ui.Text(c, card.Reason).FontSize(nui.FSSm).TextColor(k.Text2)
		if card.Text != "" {
			ui.Text(c, card.Text).FontSize(nui.FSSm).TextColor(k.Text)
		}
		if status := st.secretaryOutcomes[card.ID]; status != "" {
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
				setSecretaryOutcome(st, card.ID, "Opened conversation")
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
				runSecretaryAction(p, st, card, "Sent a message", func(ctx context.Context, s client.Source) error {
					return s.Prompt(ctx, card.Session, client.PromptInput{Text: card.Text, ID: card.ID})
				})
			})
		case "stop", "resume":
			label, action, status := "Stop", "cancel", "Stopped an agent"
			if card.Action == "resume" {
				label, action, status = "Resume", "resume", "Resumed an agent"
			}
			button(label, nui.BtnDefault, func() {
				runSecretaryAction(p, st, card, status, func(ctx context.Context, s client.Source) error {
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
				if ap, ok := s.(client.Approver); ok {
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
		button("Approve once", nui.BtnDefault, answer("allow_once", "Suggestion approved"))
		button("Deny", nui.BtnDefault, answer("reject_once", "Suggestion denied"))
	})
}

func setSecretaryOutcome(st *state, id, status string) {
	if st.secretaryOutcomes == nil {
		st.secretaryOutcomes = make(map[string]string)
	}
	st.secretaryOutcomes[id] = status
}

func runSecretaryAction(p *nui.Page, st *state, card client.SecretaryAction, status string, act func(context.Context, client.Source) error) {
	if st.secretaryOutcomes[card.ID] != "" {
		return
	}
	setSecretaryOutcome(st, card.ID, "Applying suggestion…")
	p.App.Do(func(ctx context.Context, s client.Source) error {
		err := act(ctx, s)
		if err != nil {
			p.App.Update(func() { delete(st.secretaryOutcomes, card.ID) })
		}
		return err
	}, func() {
		setSecretaryOutcome(st, card.ID, status)
		if card.Session != "" {
			p.App.Reload("session:" + card.Session)
		}
	})
}
