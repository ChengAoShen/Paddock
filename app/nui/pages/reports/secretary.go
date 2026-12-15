package reports

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The Secretary Bot on the report page: its last answer in its three
// parts (已处理 / 待你确认 / 需要你, client.SecretaryParts), each a card;
// under 待你确认 the proposals that wait for the person's yes (a retry,
// a review, a batch, a 总是允许 rule, a plan): the approval queue's items,
// each with 确认 and 取消 (the Hub applies a confirm);
// and the last proposal the person decided, with how it went. An answer
// not in three parts shows whole in one card.

// partTitle is a part's heading, and its icon.
func partTitle(kind string) (string, string) {
	switch kind {
	case client.PartHandled:
		return nui.T("Handled"), "check"
	case client.PartConfirm:
		return nui.T("For you to confirm"), "verified_user"
	}
	return nui.T("Needs you"), "notifications_active"
}

func secretarySection(c *ui.Context, p *nui.Page, w *client.Workspace) {
	s := w.Secretary
	items := client.ProposalItems(w)
	on := s != nil && s.Enabled
	if !on && len(items) == 0 {
		return
	}
	if on && s.Last == "" && len(items) == 0 {
		return
	}
	if !on {
		// The Bot is off, yet proposals wait (the person's own quick
		// cards, or the Bot's from before): they show on their own.
		nui.GroupHead(c, nui.T("For you to confirm"))
		kit.Card(c.Key("confirm")).Children(func() { proposals(c, p, w, items) })
		return
	}
	k := nui.Tok(c)
	nui.GroupHead(c, nui.T("Secretary Bot"))
	ui.Column(c).Gap(10).MinWidth(0).Children(func() {
		parts, ok := client.SecretaryParts(s.Last)
		if !ok && s.Last != "" {
			kit.Card(c).Children(func() {
				head(c, p, s, nui.T("Secretary Bot"), "", true)
				ui.Text(c, s.Last).FontSize(nui.FSSm).LineHeight(1.5).TextColor(k.Text).MaxLines(8).Wrap()
			})
		}
		confirmShown := false
		for pi, part := range parts {
			title, icon := partTitle(part.Kind)
			kit.Card(c.Key(part.Kind)).Children(func() {
				head(c, p, s, title, icon, pi == 0)
				if len(part.Lines) == 0 && !(part.Kind == client.PartConfirm && len(items) > 0) && !(part.Kind == client.PartHandled && len(s.Granted) > 0) {
					kit.Faint(c, nui.T("Nothing"))
				}
				for i, l := range part.Lines {
					ui.Row(c.Key(fmt.Sprint(i))).Gap(8).AlignItems(ui.Start).MinWidth(0).Children(func() {
						kit.Faint(c, "·").Shrink(0)
						ui.Text(c, plain(l)).FontSize(nui.FSSm).LineHeight(1.45).TextColor(k.Text).Wrap().Grow(1).MinWidth(0)
					})
				}
				if part.Kind == client.PartHandled {
					granted(c, s)
				}
				if part.Kind == client.PartConfirm {
					confirmShown = true
					proposals(c, p, w, items)
				}
			})
		}
		if !confirmShown && len(items) > 0 {
			kit.Card(c.Key("confirm")).Children(func() {
				title, icon := partTitle(client.PartConfirm)
				head(c, p, s, title, icon, len(parts) == 0)
				proposals(c, p, w, items)
			})
		}
		if l := s.LastHandled; l != nil {
			kit.Faint(c, nui.T("Last handled {0}: {1} ({2})", nui.AgoText(l.At), l.What, l.Outcome))
		}
	})
}

// granted are the 已处理 lines of what the person's standing grants let
// the Bot do itself in the last day: each says so, whatever the Bot wrote.
func granted(c *ui.Context, s *client.Secretary) {
	k := nui.Tok(c)
	for i, g := range s.Granted {
		ui.Row(c.Key(fmt.Sprint("g", i))).Gap(8).AlignItems(ui.Start).MinWidth(0).Children(func() {
			nui.Icon(c, "bolt", 13).TextColor(k.Text3).Shrink(0)
			ui.Text(c, nui.T("On its own, under your standing grant: {0}", g.What)).FontSize(nui.FSSm).LineHeight(1.45).TextColor(k.Text).Wrap().Grow(1).MinWidth(0).
				Tooltip(g.Outcome)
			kit.Faint(c, nui.Ago(g.At)).Shrink(0)
		})
	}
}

// head is a part's head: the Bot's avatar, the part's name, when it said
// it, and a way to its conversation.
func head(c *ui.Context, p *nui.Page, s *client.Secretary, title, icon string, first bool) {
	k := nui.Tok(c)
	kit.Row(c).Children(func() {
		kit.SecretaryAvatar(c, 20)
		if icon != "" {
			nui.Icon(c, icon, 14).TextColor(k.Text2).Shrink(0)
		}
		ui.Text(c, title).FontSize(nui.FSSm).FontWeight(650).TextColor(k.Text).SingleLine()
		ui.Spacer(c)
		if !first {
			return
		}
		if !s.LastTime.IsZero() {
			kit.Faint(c, nui.Ago(s.LastTime))
		}
		if s.Session != "" && nui.Btn(c, nui.T("Open conversation"), "forum", nui.BtnGhost, nui.BtnXs).Clicked() {
			p.Go("/session/" + s.Session)
		}
	})
}

// plain is a line without Markdown's marks.
func plain(s string) string {
	return strings.NewReplacer("**", "", "`", "", "__", "").Replace(s)
}

// proposals are the cards that wait for the person's yes: the approval
// queue's proposal items (client.ProposalItems), answered there.
func proposals(c *ui.Context, p *nui.Page, w *client.Workspace, items []client.Approval) {
	may := nui.Can(w, "full")
	for _, a := range items {
		pr := a.Proposal
		label, lines, danger := proposalText(*pr)
		proposal(c.Key(a.ID), p, a.ID, may, label, lines, pr.Reason(), pr.Err(), pr.Stale(), danger)
	}
}

// proposalText is a proposal's label, its lines, and whether it removes
// something (its Confirm is red).
func proposalText(pr client.Proposal) (string, []string, bool) {
	switch {
	case pr.Work != nil:
		return workLabel(*pr.Work), workLines(*pr.Work), false
	case pr.Rule != nil:
		rp := pr.Rule
		verb := nui.T("Always allow")
		if rp.Decision == "reject" {
			verb = nui.T("Always reject")
		}
		var lines []string
		if what := strings.TrimSpace(rp.Tool + " " + rp.Pattern); what != "" {
			lines = append(lines, verb+": "+what)
		}
		if rp.Project != "" {
			lines = append(lines, nui.T("In project")+": "+rp.Project)
		}
		if rp.Agent != "" {
			lines = append(lines, nui.T("Agent")+": "+rp.Agent)
		}
		return nui.T("Proposed rule"), lines, false
	case pr.Plan != nil:
		pp := pr.Plan
		label := nui.T("Proposed plan")
		switch pp.Op {
		case "change":
			label = nui.T("Proposed change")
		case "delete":
			label = nui.T("Proposed deletion")
		}
		lines := []string{pp.Title}
		if pp.Agent != "" {
			lines = append(lines, nui.T("Who does it")+": "+pp.Agent)
		}
		lines = append(lines, pp.Changes...)
		return label, lines, pp.Op == "delete"
	}
	return nui.T("Proposed steps"), nil, false
}

// workLabel names a work proposal.
func workLabel(wp client.WorkProposal) string {
	switch wp.Kind {
	case "retry":
		return nui.T("Proposed retry")
	case "review":
		return nui.T("Proposed review")
	case "team":
		return nui.T("Proposed team")
	case "delegate":
		return nui.T("Proposed task")
	case "goal":
		return nui.T("Proposed goal")
	case "accept":
		return nui.T("Proposed acceptance")
	case "merge":
		return nui.T("Proposed merge")
	}
	return cmp.Or(wp.Title, nui.T("Proposed steps"))
}

// workLines are a work proposal's steps, a line each.
func workLines(wp client.WorkProposal) []string {
	var out []string
	for _, st := range wp.Steps {
		who := cmp.Or(st.Target, strings.Join(st.ApprovalIDs, ", "))
		var l string
		switch st.Action {
		case "retry":
			l = nui.T("Retry {0}", who)
		case "review":
			by := st.By
			if by == "self" || by == "" {
				by = who
			}
			l = nui.T("Review {0}'s changes, by {1}", who, by)
		case "message":
			l = nui.T("Message {0}", who)
		case "stop":
			l = nui.T("Stop {0}", who)
		case "resume":
			l = nui.T("Resume {0}", who)
		case "approval":
			l = nui.T("Allow {0}", who)
			if st.Decision == "reject" {
				l = nui.T("Reject {0}", who)
			}
		case "team":
			out = append(out, teamLines(st.Team)...)
			continue
		case "delegate":
			l = nui.T("Give {0} the task", who)
		case "goal":
			if st.Clear {
				l = nui.T("Clear {0}'s goal", who)
				break
			}
			l = nui.T("Set {0}'s goal", who)
			if st.Check != "" {
				l += " (" + nui.T("Met when: {0}", st.Check) + ")"
			}
		case "accept":
			l = nui.T("Accept {0}'s report {1}", who, st.Report)
		case "merge":
			l = nui.T("Merge the work of {0}", strings.Join(st.Names, ", "))
			if st.Target != "" {
				l = nui.T("Merge the work of {0} into {1}", strings.Join(st.Names, ", "), st.Target)
			}
		default:
			l = st.Action + " " + who
		}
		if st.Text != "" {
			l += ": " + st.Text
		}
		out = append(out, l)
	}
	return out
}

// teamLines are a proposed team: where, how it is made, each member's
// program and model, and its task.
func teamLines(t *client.TeamPlan) []string {
	if t == nil {
		return nil
	}
	seat := func(s client.TeamPlanSeat) string {
		out := programName(s.Agent)
		if s.Model != "" {
			out += " · " + nui.ProgramModelName(s.Model)
		}
		if s.Name != "" {
			out = s.Name + ": " + out
		}
		return out
	}
	lines := []string{nui.T("A team in {0}: {1}", cmp.Or(t.ProjectName, t.Project), templateName(t.Template))}
	lines = append(lines, nui.T("Lead")+": "+seat(t.Lead))
	for _, w := range t.Workers {
		lines = append(lines, nui.T("Member")+": "+seat(w))
	}
	return append(lines, nui.T("Task")+": "+t.Task)
}

// programName is an agent program's name.
func programName(id string) string {
	switch id {
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "gemini":
		return "Gemini CLI"
	}
	return id
}

// templateName is a team's template in words.
func templateName(t string) string {
	switch t {
	case "lead_workers":
		return nui.T("a lead and workers")
	case "versions":
		return nui.T("versions to compare")
	case "executor_advisor":
		return nui.T("with an advisor")
	}
	return nui.T("one agent")
}

// proposal is one card that waits for the person's yes: what it is, its
// lines, why, what went wrong at a confirm, and 确认 / 取消.
func proposal(c *ui.Context, p *nui.Page, key string, may bool, label string, lines []string, reason, errText string, stale, danger bool) {
	k := nui.Tok(c)
	st := stateOf(p.App)
	kit.Card(c).Padding(10, 12).Gap(6).Children(func() {
		kit.Row(c).Children(func() {
			s := kit.Done
			if danger {
				s = kit.Err
			}
			kit.Pill(c, label, s)
		})
		for i, l := range lines {
			ui.Text(c.Key(fmt.Sprint(i)), plain(l)).FontSize(nui.FSSm).TextColor(k.Text).Wrap()
		}
		if reason != "" {
			kit.Faint(c, reason).Wrap()
		}
		if errText != "" {
			nui.ErrorText(c, errText)
		}
		if !may {
			return
		}
		busy := st.busy[key]
		kit.Row(c).Children(func() {
			kind := nui.BtnPrimary
			if danger {
				kind = nui.BtnDanger
			}
			do := func(yes bool) {
				st.busy[key] = true
				decision := client.DecisionDismiss
				if yes {
					decision = client.DecisionConfirm
				}
				p.App.DoErr(func(ctx context.Context, s client.Source) error {
					a, ok := s.(client.SessionAPI)
					if !ok {
						return client.ErrUnsupported
					}
					return a.AnswerWith(ctx, client.AnswerInput{ID: key, Decision: decision})
				}, func(error) { delete(st.busy, key) })
			}
			b := nui.Btn(c, nui.T("Confirm"), "check", kind, nui.BtnSm).Disabled(busy || stale)
			if p.Phone {
				b.Height(40)
			}
			if b.Clicked() {
				do(true)
			}
			b = nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Disabled(busy)
			if p.Phone {
				b.Height(40)
			}
			if b.Clicked() {
				do(false)
			}
		})
	})
}
