package reports

import (
	"cmp"
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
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

// part is one card of the Secretary's answer.
type part struct {
	kind        string // client.PartHandled…; "" the whole answer
	title, icon string
	lines       []string
	first       bool // it says when, and has the way to the conversation
	granted     []client.GrantedAction
	confirm     bool // the proposals are in it
}

// partsOf are the cards of the Secretary's last answer; pending: proposals
// wait for the person's yes.
func partsOf(sec *client.Secretary, pending bool) []part {
	if !secretaryShows(sec, pending) {
		return nil
	}
	if !sec.Enabled {
		return []part{{kind: client.PartConfirm, confirm: true}}
	}
	var out []part
	said, ok := client.SecretaryParts(sec.Last)
	if !ok && sec.Last != "" {
		out = append(out, part{title: nui.T("Secretary Bot"), lines: []string{client.ScrubIDs(sec.Last)}, first: true})
	}
	confirm := false
	for i, x := range said {
		pt := part{kind: x.Kind, lines: x.Lines, first: i == 0, confirm: x.Kind == client.PartConfirm}
		pt.title, pt.icon = partTitle(x.Kind)
		if x.Kind == client.PartHandled {
			pt.granted = sec.Granted
		}
		confirm = confirm || pt.confirm
		out = append(out, pt)
	}
	if !confirm && pending {
		pt := part{kind: client.PartConfirm, first: len(said) == 0, confirm: true}
		pt.title, pt.icon = partTitle(pt.kind)
		out = append(out, pt)
	}
	return out
}

// secretaryShows: the Bot is on and said something, or proposals wait (the
// person's own quick cards, or the Bot's from before it was turned off:
// they show on their own).
func secretaryShows(sec *client.Secretary, pending bool) bool {
	return pending || sec != nil && sec.Enabled && sec.Last != ""
}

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

func secretarySection(p *nui.Page) {
	items := nui.PickList(p, client.ProposalItems)
	pending := func() bool { return len(items.Get()) > 0 }
	parts := nui.PickList(p, func(w *client.Workspace) []part {
		sec := w.Secretary
		if sec == nil {
			sec = &client.Secretary{}
		}
		return partsOf(sec, pending())
	})
	on := nui.Pick(p, secretaryOn)
	ui.Show(func() bool { return len(parts.Get()) > 0 }, func() {
		nui.GroupHead(func() string {
			if on.Get() {
				return nui.T("Secretary Bot")
			}
			return nui.T("For you to confirm")
		})
		cards(func() {
			ui.For(parts, func(x part) string { return x.kind }, func(x part) {
				kit.Card().Children(func() { partCard(p, x, items) })
			})
			handled := nui.PickList(p, func(w *client.Workspace) client.LastHandled {
				if secretaryOn(w) && w.Secretary.LastHandled != nil {
					return *w.Secretary.LastHandled
				}
				return client.LastHandled{}
			})
			nui.ShownLine(func() string {
				l := handled.Get()
				if l.What == "" {
					return ""
				}
				return nui.T("Last handled {0}: {1} ({2})", p.AgoText(l.At)(), l.What, l.Outcome)
			}, nil, s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3), s.SingleLine(true))
		})
	})
}

// partCard is what a part's card holds.
func partCard(p *nui.Page, x part, items *ui.Memo[[]client.Approval]) {
	if x.title != "" {
		partHead(p, x)
	}
	if x.kind == "" {
		ui.Text(x.lines[0]).Style(body, s.LineHeight(1.5), s.MaxLines(8))
		return
	}
	line := func(mark func(), text string) ui.Element {
		var t ui.Element
		ui.Row().Style(s.Gap(8), s.Align(s.Start), s.MinWidth(0)).Children(func() {
			mark()
			t = ui.Text(text).Style(body, s.Grow(1))
		})
		return t
	}
	for _, l := range x.lines {
		line(func() { kit.Faint("·").Style(s.NoShrink(true)) }, plain(l))
	}
	// What the person's standing grants let the Bot do itself in the last
	// day: each says so, whatever the Bot wrote.
	for _, g := range x.granted {
		ui.Row().Style(s.Gap(8), s.Align(s.Start), s.MinWidth(0)).Children(func() {
			small("bolt")
			ui.Text(nui.T("On its own, under your standing grant: {0}", g.What)).Style(body, s.Shrink(1), s.MinWidth(0)).Tooltip(g.Outcome)
			ui.Spacer()
			kit.Faint(p.Ago(g.At)).Style(s.NoShrink(true))
		})
	}
	if x.title != "" && len(x.lines)+len(x.granted) == 0 {
		ui.Show(func() bool { return !x.confirm || len(items.Get()) == 0 }, func() { kit.Faint(nui.T("Nothing")) })
	}
	if x.confirm {
		ui.For(items, func(a client.Approval) string { return a.ID }, func(a client.Approval) { proposal(p, a) })
	}
}

// partHead is a part's head: the Bot's avatar, the part's name, when it
// said it, and a way to its conversation.
func partHead(p *nui.Page, x part) {
	type said struct {
		at      time.Time
		session string
	}
	last := nui.Pick(p, func(w *client.Workspace) said {
		if w.Secretary == nil {
			return said{}
		}
		return said{w.Secretary.LastTime, w.Secretary.Session}
	})
	kit.Row().Children(func() {
		kit.SecretaryAvatar(20)
		if x.icon != "" {
			nui.Icon(x.icon, 14).Style(s.TextColor(nui.Tok().Text2), s.NoShrink(true))
		}
		ui.Text(x.title).Style(name)
		ui.Spacer()
		if !x.first {
			return
		}
		kit.Faint(func() string { return p.Ago(last.Get().at)() })
		ui.Show(func() bool { return last.Get().session != "" }, func() {
			nui.Btn(nui.T("Open conversation"), "forum", nui.BtnGhost, nui.BtnXs).OnClick(func() { p.Go("/session/" + last.Get().session) })
		})
	})
}

// plain is a line without Markdown's marks.
func plain(s string) string {
	return client.ScrubIDs(strings.NewReplacer("**", "", "`", "", "__", "").Replace(s))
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

// proposal is one card that waits for the person's yes, answered there (the
// approval queue's item): what it is, its lines, why, what went wrong at a
// confirm, and 确认 / 取消.
func proposal(p *nui.Page, a client.Approval) {
	pr, st := a.Proposal, stateOf(p.App)
	label, lines, danger := proposalText(*pr)
	state, kind := kit.Done, nui.BtnPrimary
	if danger {
		state, kind = kit.Err, nui.BtnDanger
	}
	busy := func() bool { return st.busy.has(a.ID) }
	answer := func(decision string) func() {
		return func() {
			st.busy.set(a.ID, true)
			p.App.DoErr(func(ctx context.Context, src client.Source) error {
				api, ok := src.(client.SessionAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return api.AnswerWith(ctx, client.AnswerInput{ID: a.ID, Decision: decision})
			}, func(error) { st.busy.set(a.ID, false) })
		}
	}
	kit.Card().Style(s.Padding(10, 12), s.Gap(6)).Children(func() {
		kit.Row().Children(func() { kit.Pill(label, state) })
		for _, l := range lines {
			ui.Text(plain(l)).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text))
		}
		if why := pr.Reason(); why != "" {
			nui.Faint(why)
		}
		if err := pr.Err(); err != "" {
			nui.ErrorText(err)
		}
		ui.Show(func() bool { return nui.Can(p.Workspace(), "full") }, func() {
			kit.Row().Children(func() {
				touch(p, nui.Btn(nui.T("Confirm"), "check", kind, nui.BtnSm)).Disabled(func() bool { return busy() || pr.Stale() }).OnClick(answer(client.DecisionConfirm))
				touch(p, nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm)).Disabled(busy).OnClick(answer(client.DecisionDismiss))
			})
		})
	})
}
