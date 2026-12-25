package session

import (
	"context"
	"reflect"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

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

// planRow is the card of a plan the Secretary Bot proposes, by its item in
// the approval queue.
func (cv *convo) planRow(item string) {
	var last client.PlanProposal
	plan := ui.NewMemoFunc(func() client.PlanProposal {
		for _, pl := range cv.bits.Get().Plans {
			if pl.ID == item {
				last = pl.Plan
			}
		}
		return last
	}, func(a, b client.PlanProposal) bool { return reflect.DeepEqual(a, b) })
	ui.DynamicOnFunc(plan.Get, func(pp client.PlanProposal) { cv.planCard(item, pp) }, func(a, b client.PlanProposal) bool { return reflect.DeepEqual(a, b) })
}

// planCard waits at the end of the chat, in the look of the home page's
// confirm card: what it is (a new plan, a change, a deletion), when (in its
// zone, and the viewer's time when that differs), the project, the agent it
// goes to, what changes. Only 确认 writes it; the Hub refuses a plan changed
// since (the card says so: ask the Bot again). 取消 drops it.
func (cv *convo) planCard(item string, pp client.PlanProposal) {
	k := nui.Tok()
	busy := func() bool { return cv.st.outcome(item) != "" }
	small := func(size float32, col s.Color) s.Attr { return s.Of(s.FontSize(size), s.TextColor(col)) }
	nui.Card().Style(s.Padding(10, 12), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			label, tone := nui.T("Proposed plan"), nui.ToneAccent
			switch pp.Op {
			case "change":
				label = nui.T("Proposed change")
			case "delete":
				label, tone = nui.T("Proposed deletion"), nui.ToneError
			}
			nui.Pill(label, tone)
			ui.Text(pp.Title).Style(small(nui.FSSm, k.Text), s.FontWeight(600), s.Grow(1), s.Shrink(1), s.MaxLines(2))
		})
		// Label and value share a first line (FieldRow centres its label on a
		// control's 32pt height, which sat below plain text).
		field := func(label, text string, col s.Color) {
			if text == "" {
				return
			}
			ui.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
				ui.Text(label).Style(small(nui.FSSm, k.Text3), s.Width(72), s.NoShrink(true))
				ui.Text(text).Style(small(nui.FSSm, col), s.Grow(1), s.Shrink(1))
			})
		}
		field(nui.T("When"), planWhen(pp), k.Text)
		field(nui.T("In project"), pp.Project, k.Text2)
		who := pp.Agent
		if who == "" && pp.Op != "delete" {
			who = nui.T("A new agent")
		}
		field(nui.T("Who does it"), who, k.Text2)
		if pp.Op == "change" {
			for _, ch := range pp.Changes {
				ui.Text(ch).Style(small(nui.FSXs, k.Text2), s.Font(nui.Mono))
			}
		}
		if pp.Reason != "" {
			ui.Text(pp.Reason).Style(small(nui.FSXs, k.Text3))
		}
		if pp.Error != "" {
			nui.ErrorText(pp.Error)
		}
		if !cv.full {
			return
		}
		ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
			btn := func(label, icon string, kind nui.BtnKind, accept bool) {
				b := nui.Btn(label, icon, kind, nui.BtnSm).Disabled(func() bool { return busy() || accept && pp.Stale }).OnClick(func() { cv.decidePlan(item, accept) })
				if cv.p.Phone {
					b.Style(s.Height(44), s.MinWidth(44))
				}
			}
			confirm := nui.BtnPrimary
			if pp.Op == "delete" {
				confirm = nui.BtnDestroy
			}
			btn(nui.T("Confirm"), "check", confirm, true)
			btn(nui.T("Cancel"), "", nui.BtnDefault, false)
		})
	})
}

// decidePlan answers the plan's item in the approval queue: the Hub writes
// it on a confirm.
func (cv *convo) decidePlan(id string, accept bool) {
	cv.st.setOutcome(id, "…")
	decision := client.DecisionDismiss
	if accept {
		decision = client.DecisionConfirm
	}
	cv.app.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(client.SessionAPI)
		if !ok {
			return nil
		}
		return api.AnswerWith(ctx, client.AnswerInput{ID: id, Decision: decision})
	}, func(error) {
		cv.st.setOutcome(id, "")
		cv.app.Refresh() // the card goes, or comes back with why
	})
}
