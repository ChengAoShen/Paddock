package session

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A plan the Secretary Bot proposes (a new one, a change, a deletion)
// waits at the end of its chat as a card, in the look of the home page's
// confirm card: what it is, when (in its zone, and the viewer's time
// when that differs), the project, the agent it goes to, what changes.
// Only 确认 writes it; the Hub refuses a plan changed since (the card
// says so: ask the Bot again). 取消 drops it.

func planProposalCard(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, item string, pp client.PlanProposal) {
	k := nui.Tok(c)
	busy := st.secretaryOutcomes[item] != ""
	nui.Card(c).Padding(10, 12).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			label, tone := nui.T("Proposed plan"), nui.ToneAccent
			switch pp.Op {
			case "change":
				label = nui.T("Proposed change")
			case "delete":
				label, tone = nui.T("Proposed deletion"), nui.ToneError
			}
			nui.Pill(c, label, tone)
			ui.Text(c, pp.Title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Grow(1).Shrink(1).MaxLines(2)
		})
		// Label and value share a first line (FieldRow centres its label
		// on a control's 32pt height, which sat below plain text).
		field := func(label, text string, color ui.Color) {
			if text == "" {
				return
			}
			ui.Row(c.Key(label)).Gap(10).AlignItems(ui.Start).Children(func() {
				ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text3).Width(72).Shrink(0)
				ui.Text(c, text).FontSize(nui.FSSm).TextColor(color).Grow(1).Shrink(1).Wrap()
			})
		}
		field(nui.T("When"), planWhen(pp), k.Text)
		field(nui.T("In project"), pp.Project, k.Text2)
		who := pp.Agent
		if who == "" && pp.Op != "delete" {
			who = nui.T("A new agent")
		}
		field(nui.T("Who does it"), who, k.Text2)
		if pp.Op == "change" && len(pp.Changes) > 0 {
			ui.Column(c).Gap(2).Children(func() {
				for _, ch := range pp.Changes {
					ui.Text(c.Key(ch), ch).FontSize(nui.FSXs).TextColor(k.Text2).Font(nui.Mono).Wrap()
				}
			})
		}
		if pp.Reason != "" {
			ui.Text(c, pp.Reason).FontSize(nui.FSXs).TextColor(k.Text3).Wrap()
		}
		if pp.Error != "" {
			nui.ErrorText(c, pp.Error)
		}
		if !nui.Can(w, "full") {
			return
		}
		ui.Row(c).Wrap().Gap(8).Children(func() {
			btn := func(label, icon string, kind nui.BtnKind, accept bool) {
				b := nui.Btn(c, label, icon, kind, nui.BtnSm).Disabled(busy || accept && pp.Stale)
				if p.Phone {
					b.Height(44).MinWidth(44)
				}
				if b.Clicked() {
					decidePlan(p, st, item, accept)
				}
			}
			confirm := nui.BtnPrimary
			if pp.Op == "delete" {
				confirm = nui.BtnDanger
			}
			btn(nui.T("Confirm"), "check", confirm, true)
			btn(nui.T("Cancel"), "", nui.BtnDefault, false)
		})
	})
}

// planWhen is the card's time: a deadline, or a repeat's next time, in
// the plan's zone with the viewer's beside it.
func planWhen(pp client.PlanProposal) string {
	switch {
	case pp.Cron != "":
		next := nui.CronNext(pp.Cron, pp.TZ, time.Now())
		words, run := nui.CronWords(pp.Cron), ""
		if !next.IsZero() {
			run = nui.ZoneRunTime(next, pp.TZ)
		}
		// The zone is said once: the next run names it when it isn't
		// the viewer's; otherwise it follows the words.
		if label := client.ZoneLabel(pp.TZ, nui.Lang() == "zh"); pp.TZ != "" && !strings.Contains(run, label) {
			if nui.Lang() == "zh" {
				words += "（" + label + "）"
			} else {
				words += " (" + label + ")"
			}
		}
		if run == "" {
			return words
		}
		return words + " · " + nui.T("Next {0}", run)
	case !pp.At.IsZero():
		return pp.At.In(nui.ZoneLoc(pp.TZ)).Format("2006-01-02") + " " + nui.ZoneWhen(pp.At, pp.TZ)
	}
	return ""
}

// decidePlan answers the plan's item in the approval queue (id): the Hub
// writes it on a confirm.
func decidePlan(p *nui.Page, st *state, id string, accept bool) {
	setSecretaryOutcome(st, id, "…")
	decision := client.DecisionDismiss
	if accept {
		decision = client.DecisionConfirm
	}
	p.App.DoErr(func(ctx context.Context, s client.Source) error {
		api, ok := s.(client.SessionAPI)
		if !ok {
			return nil
		}
		return api.AnswerWith(ctx, client.AnswerInput{ID: id, Decision: decision})
	}, func(err error) {
		delete(st.secretaryOutcomes, id)
		p.App.Refresh() // the card goes, or comes back with why
	})
}
