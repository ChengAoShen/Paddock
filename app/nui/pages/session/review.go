package session

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Review (审查): one action. "Review" on a finished turn's changed-files
// line, on the Changes panel and in the header's ⋯ opens one small sheet:
// WHAT (the uncommitted changes, against a branch, one commit) and WHO:
// the agent itself (its program's own command where it has one: Codex
// /review, Claude Code /code-review when it lists it), another agent of
// the team (those on another vendor's model marked), or a new reviewer of
// a program and model (the seat picker). By default an agent of the team
// on another vendor's model, else itself. Another agent's findings come
// back as a review card with "Send back", which gives them to this agent
// as its next message.
//
// "Add a review…" in the ⋯ (beside "Add an advisor…") puts the rule on a team's agent: when it
// reports done, the reviewer looks, its findings go back by themselves,
// at most N rounds (internal/team review.go).

// Who in the sheet: the agent itself, a new reviewer, or an agent's id.
const (
	whoSelf = "self"
	whoNew  = "new"
)

// reviewSheet is what the review dialog asks. rule: it sets the rule "when
// done, X reviews" (no WHAT, no itself; rounds).
type reviewSheet struct {
	rule               bool
	what, base, commit *ui.Signal[string] // what: client.ReviewUncommitted, ReviewBranch, ReviewCommit
	who                *ui.Signal[string] // whoSelf, whoNew or an agent's session id
	rounds             *ui.Signal[string]
	seat               *ui.Signal[client.Agent]
	had                bool // the rule was on when the dialog opened
}

// canReview: a conversation that can be reviewed from here (not the
// secretary's or an advisor's).
func canReview(d *client.SessionDetail) bool { return !isSecretary(d.Agent) && !isAdvisor(d.Agent) }

// ownReviewCommand is the program's own review command, "" when it has
// none Paddock knows of.
func ownReviewCommand(d *client.SessionDetail) string {
	switch {
	case d.Agent.Program == "codex" && (nativeCodex(d) || client.HasCommand(d.Commands, client.CmdReview)):
		return "/review"
	case d.Agent.Program == "claude" && client.HasCommand(d.Commands, "code-review"):
		return "/code-review"
	}
	return ""
}

// vendorOf is the vendor an agent's model is of: its model's icon key,
// else its program's.
func vendorOf(a client.Agent) string {
	if a.ModelIcon != "" {
		return a.ModelIcon
	}
	if v := client.IconFor(a.Model); v != "" {
		return v
	}
	return a.Icon
}

// reviewPeers are the agents of the team that can review this one: the
// team's working agents and its advisor, not this one, its history or
// sub-agents.
func reviewPeers(d *client.SessionDetail, w *client.Workspace) []client.Agent {
	if w == nil || d.Agent.TaskID == "" {
		return nil
	}
	var out []client.Agent
	for _, a := range w.Agents {
		if a.ID == d.Agent.ID || a.TaskID != d.Agent.TaskID || a.Planned || a.HandedTo != "" {
			continue
		}
		switch a.Role {
		case client.RoleSubagent, client.RoleHistory, client.RoleSecretary:
			continue
		}
		out = append(out, a)
	}
	return out
}

// defaultWho is an agent of the team on another vendor's model, else the
// agent itself (a rule: else a new reviewer).
func defaultWho(d *client.SessionDetail, w *client.Workspace, rule bool) string {
	for _, a := range reviewPeers(d, w) {
		if vendorOf(a) != vendorOf(d.Agent) {
			return a.ID
		}
	}
	if rule {
		if ps := reviewPeers(d, w); len(ps) > 0 {
			return ps[0].ID
		}
		return whoNew
	}
	return whoSelf
}

// otherSeat is a new reviewer's program by default: an installed program
// of another vendor than the agent's, else its own.
func otherSeat(d *client.SessionDetail, w *client.Workspace) client.Agent {
	if w != nil {
		for _, pr := range w.Programs {
			if pr.Installed && pr.ID != d.Agent.Program && pr.Icon != d.Agent.Icon {
				return client.Agent{Program: pr.ID, Model: pr.Model, Icon: pr.Icon, ProgramName: pr.Name, Status: client.StatusIdle}
			}
		}
	}
	return client.Agent{Program: d.Agent.Program, Icon: d.Agent.Icon, ProgramName: d.Agent.ProgramName, Model: d.Agent.Model, Status: client.StatusIdle}
}

// taskOf is the conversation's task in the workspace.
func taskOf(d *client.SessionDetail, w *client.Workspace) *client.Task {
	if w != nil {
		for i := range w.Tasks {
			if w.Tasks[i].ID == d.Agent.TaskID {
				return &w.Tasks[i]
			}
		}
	}
	return &d.Task
}

// whoOptions are the sheet's reviewers: itself, the team's agents, a new
// one.
func whoOptions(d *client.SessionDetail, w *client.Workspace, rule bool) []nui.Option {
	var opts []nui.Option
	if !rule {
		hint := nui.T("Paddock's review brief")
		if cmd := ownReviewCommand(d); cmd != "" {
			hint = nui.T("Its own {0}", cmd)
		}
		opts = append(opts, nui.Option{Value: whoSelf, Label: nui.T("Itself"), Logo: d.Agent.Icon, Hint: hint})
	}
	for _, a := range reviewPeers(d, w) {
		label := nui.RoleName(a)
		if a.ProgramName != "" {
			label += " · " + a.ProgramName
		}
		hint := client.ModelLabel(nil, a.Model)
		if vendorOf(a) != vendorOf(d.Agent) {
			hint = nui.T("Another vendor") + " · " + hint
		}
		opts = append(opts, nui.Option{Value: a.ID, Label: label, Logo: a.Icon, Hint: hint})
	}
	return append(opts, nui.Option{Value: whoNew, Label: nui.T("A new reviewer agent…"), Icon: "plus"})
}

// ruleLabel is the ⋯'s line for the rule: what it is, when on.
func ruleLabel(d *client.SessionDetail, w *client.Workspace) (string, bool) {
	r, ok := client.RuleOf(taskOf(d, w), d.Agent)
	if !ok {
		return nui.T("Add a review…"), false
	}
	by := r.Program
	switch {
	case r.By == client.ReviewByAdvisor:
		by = nui.T("Advisor")
	case r.By != "" && w != nil:
		for _, a := range w.Agents {
			if a.ID == r.By {
				by = nui.RoleName(a)
			}
		}
	}
	return nui.T("Reviewed by {0} when done", by), true
}

// reviewButton is the small "Review" button of the files line and the
// Changes panel.
func (cv *convo) reviewButton() {
	if !cv.full || cv.bare() || cv.kind == kindSub {
		return
	}
	tall(cv.p, nui.Btn(nui.T("Review"), "magnifyingglass", nui.BtnGhost, nui.BtnXs)).Tooltip(nui.T("Have the changes reviewed")).OnClick(func() { cv.openReview(false) })
}

// newReview is the dialog as it opens.
func newReview(d *client.SessionDetail, w *client.Workspace, rule bool) *reviewSheet {
	rs := &reviewSheet{rule: rule, what: ui.NewSignal(client.ReviewUncommitted), base: ui.NewSignal("main"), commit: ui.NewSignal(""),
		who: ui.NewSignal(defaultWho(d, w, rule)), seat: ui.NewSignalFunc(otherSeat(d, w), nil), rounds: ui.NewSignal(fmt.Sprint(client.DefaultReviewRounds))}
	r, ok := client.RuleOf(taskOf(d, w), d.Agent)
	if !rule || !ok {
		return rs
	}
	rs.had = true
	rs.rounds.Set(fmt.Sprint(max(r.Rounds, 1)))
	switch {
	case r.By == client.ReviewByAdvisor:
		if t := taskOf(d, w); t != nil && t.Advisor != nil {
			rs.who.Set(t.Advisor.Session)
		}
	case r.By != "":
		rs.who.Set(r.By)
	default:
		rs.who.Set(whoNew)
		rs.seat.Set(client.Agent{Program: r.Program, Model: r.Model, Status: client.StatusIdle})
	}
	return rs
}

// ready says, followed, whether it can be asked for.
func (rs *reviewSheet) ready() bool {
	if rs.rule {
		return rs.who.Get() != whoSelf
	}
	switch rs.what.Get() {
	case client.ReviewCommit:
		return strings.TrimSpace(rs.commit.Get()) != ""
	case client.ReviewBranch:
		return strings.TrimSpace(rs.base.Get()) != ""
	}
	return true
}

// openReview opens the review dialog (rule: the rule's).
func (cv *convo) openReview(rule bool) {
	d, w := cv.d(), cv.w()
	rs := newReview(d, w, rule)
	title, ok := nui.T("Review the changes"), nui.T("Start review")
	if rule {
		title, ok = nui.T("Add a review"), nui.T("Save")
	}
	cv.app.OpenDialog(func(open *ui.Signal[bool]) {
		do := nui.DialogFoot(ok, nui.BtnPrimary, func() bool { return !rs.ready() }, func() {
			open.Set(false)
			cv.sendReview(d, w, rs)
		})
		nui.Modal(open, title, 460, func(func()) { rs.view(cv.p, d, w) }, func(done func()) {
			if rs.had {
				nui.Btn(nui.T("Turn off"), "", nui.BtnGhost, nui.BtnMd).OnClick(func() {
					done()
					cv.dropRule()
				})
				ui.Spacer()
			}
			do(done)
		}, nui.Busy(func() bool { return rs.what.Get() != client.ReviewUncommitted }))
	})
}

// view is the dialog's body.
func (rs *reviewSheet) view(p *nui.Page, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok()
	head := func(text string) {
		ui.Text(text).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text2))
	}
	is := func(sig *ui.Signal[string], v string) func() bool { return func() bool { return sig.Get() == v } }
	if rs.rule {
		nui.Faint(nui.T("When this agent reports done, the reviewer looks first; its findings go back by themselves."))
	} else {
		head(nui.T("What"))
		nui.Seg(rs.what, nui.Opts(client.ReviewUncommitted, nui.T("Uncommitted changes"), client.ReviewBranch, nui.T("Against a branch"), client.ReviewCommit, nui.T("A commit")), nil)
		ui.Show(is(rs.what, client.ReviewBranch), func() {
			nui.TextBox(rs.base, nui.T("Base branch")).Style(s.Width(s.Fill)).Label(nui.T("Base branch"))
		})
		ui.Show(is(rs.what, client.ReviewCommit), func() {
			nui.TextBox(rs.commit, nui.T("Commit")).Style(s.Width(s.Fill), s.Font(nui.Mono)).AutoFocus().Label(nui.T("Commit"))
		})
	}
	head(nui.T("Who"))
	nui.Dropdown(rs.who, whoOptions(d, w, rs.rule), nui.DropdownOpts{Field: true, Placeholder: nui.T("Choose a reviewer")}, nil).Style(s.Width(s.Fill))
	ui.Show(is(rs.who, whoNew), func() {
		seatFields(p, rs.seat)
		nui.Faint(nui.T("It joins the team, reads the folder and changes nothing."))
	})
	if !rs.rule && ownReviewCommand(d) == "" {
		ui.Show(is(rs.who, whoSelf), func() {
			nui.Faint(nui.T("Its program has no review command: Paddock sends it the diff to review."))
		})
	}
	if rs.rule {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(nui.T("At most")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
			nui.Seg(rs.rounds, nui.Opts("1", "1", "2", "2", "3", "3", "5", "5"), nil)
			ui.Text(nui.T("rounds, then it stops and says so")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.Shrink(1))
		})
	}
}

// seatFields choose a program and a model for an agent not started yet.
func seatFields(p *nui.Page, seat *ui.Signal[client.Agent]) {
	nui.SeatPicker(p, func() nui.Seat { return nui.Seat{Agent: seat.Get(), Step: true} }, nui.SeatOpts{Fill: true}, func(ch nui.SeatChange) {
		if ch.Action == nui.SeatWrite {
			seat.Set(client.Agent{Program: ch.Program, Model: ch.Model, Status: client.StatusIdle})
		}
	})
}

// by is who the dialog chose, as the Hub takes it.
func (rs *reviewSheet) by(d *client.SessionDetail, w *client.Workspace) client.ReviewBy {
	who, seat := rs.who.Peek(), rs.seat.Peek()
	switch who {
	case whoSelf:
		return client.ReviewBy{Self: true}
	case whoNew:
		return client.ReviewBy{Program: seat.Program, Model: seat.Model}
	}
	if t := taskOf(d, w); rs.rule && t != nil && t.Advisor != nil && t.Advisor.Session == who {
		return client.ReviewBy{Session: client.ReviewByAdvisor}
	}
	return client.ReviewBy{Session: who}
}

// sendReview asks for the review, or sets the rule.
func (cv *convo) sendReview(d *client.SessionDetail, w *client.Workspace, rs *reviewSheet) {
	by, rounds := rs.by(d, w), rs.rounds.Peek()
	in := client.ReviewInput{What: rs.what.Peek(), Base: strings.TrimSpace(rs.base.Peek()), Commit: strings.TrimSpace(rs.commit.Peek()), By: by}
	cv.app.Do(func(ctx context.Context, src client.Source) error {
		t, err := teamOps(src)
		if err != nil {
			return err
		}
		if rs.rule {
			n, _ := strconv.Atoi(rounds)
			return t.SetReviewRule(ctx, cv.id, client.ReviewRuleInput{By: by, Rounds: n})
		}
		return t.Review(ctx, cv.id, in)
	}, func() {
		if rs.rule {
			cv.app.Toast(nui.T("The rule is on"))
		}
		cv.reload()
	})
}

func (cv *convo) dropRule() {
	cv.app.Do(func(ctx context.Context, src client.Source) error {
		t, err := teamOps(src)
		if err != nil {
			return err
		}
		return t.DropReviewRule(ctx, cv.id)
	}, func() { cv.app.Toast(nui.T("The rule is off")) })
}
