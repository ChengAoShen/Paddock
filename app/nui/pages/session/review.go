package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/egoist/mygo/ui/markdown"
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

// reviewSheet is the review sheet's state (st.bg.review).
type reviewSheet struct {
	open bool
	// rule: the sheet sets the rule "when done, X reviews" (no WHAT, no
	// itself; rounds).
	rule         bool
	what         string // client.ReviewUncommitted, ReviewBranch, ReviewCommit
	base, commit string
	who          string // whoSelf, whoNew or an agent's session id
	seat         client.Agent
	rounds       string
	had          bool // the rule was on when the sheet opened
}

// canReview: a conversation that can be reviewed from here (not the
// secretary's or an advisor's; a person who may change things).
func canReview(p *nui.Page, d *client.SessionDetail) bool {
	return !bare(d.Agent) && nui.Can(p.Workspace(), "full")
}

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

// openReview opens the review sheet (rule: the rule's).
func openReview(st *state, d *client.SessionDetail, w *client.Workspace, rule bool) {
	rs := &reviewSheet{open: true, rule: rule, what: client.ReviewUncommitted, base: "main", who: defaultWho(d, w, rule),
		seat: otherSeat(d, w), rounds: fmt.Sprint(client.DefaultReviewRounds)}
	if rule {
		if r, ok := client.RuleOf(taskOf(d, w), d.Agent); ok {
			rs.had, rs.rounds = true, fmt.Sprint(max(r.Rounds, 1))
			switch {
			case r.By == client.ReviewByAdvisor:
				if t := taskOf(d, w); t != nil && t.Advisor != nil {
					rs.who = t.Advisor.Session
				}
			case r.By != "":
				rs.who = r.By
			default:
				rs.who = whoNew
				rs.seat = client.Agent{Program: r.Program, Model: r.Model, Status: client.StatusIdle}
			}
		}
	}
	st.bg.review = rs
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

// targetText is what a review looked at, as the Hub says it
// (internal/team review.go reviewDiff), in the person's words.
func targetText(s string) string {
	switch {
	case s == "the uncommitted changes":
		return nui.T("Uncommitted changes")
	case s == "its done report":
		return nui.T("Its done report")
	case strings.HasPrefix(s, "the changes against "):
		return nui.T("Against {0}", strings.TrimPrefix(s, "the changes against "))
	case strings.HasPrefix(s, "commit "):
		return nui.T("Commit {0}", strings.TrimPrefix(s, "commit "))
	}
	return s
}

// programLogo is a program's icon key.
func programLogo(w *client.Workspace, id string) string {
	if w != nil {
		for _, pr := range w.Programs {
			if pr.ID == id {
				return pr.Icon
			}
		}
	}
	return client.IconFor(id)
}

// reviewButton is the small "Review" button of the files line and the
// Changes panel.
func reviewButton(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	if !canReview(p, d) {
		return
	}
	if nui.Btn(c, nui.T("Review"), "magnifyingglass", nui.BtnGhost, nui.BtnXs).Tooltip(nui.T("Have the changes reviewed")).Clicked() {
		openReview(st, d, w, false)
	}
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

// reviewSheetView is the sheet.
func reviewSheetView(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	rs := st.bg.review
	if rs == nil {
		return
	}
	k := nui.Tok(c)
	title := nui.T("Review the changes")
	if rs.rule {
		title = nui.T("Add a review")
	}
	ready := !(rs.what == client.ReviewCommit && strings.TrimSpace(rs.commit) == "" || rs.what == client.ReviewBranch && strings.TrimSpace(rs.base) == "")
	if rs.rule {
		ready = rs.who != whoSelf
	}
	nui.GuardDialog(c, &rs.open, []nui.DialogOpt{nui.Busy(rs.what != client.ReviewUncommitted)}, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.Scrim)
		panel.Width(460).Padding(20).Gap(14).Radius(nui.RCard).Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow).Label(title)
		panel.Children(func() {
			ui.Text(c, title).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text)
			if rs.rule {
				nui.Faint(c, nui.T("When this agent reports done, the reviewer looks first; its findings go back by themselves."))
			} else {
				ui.Column(c).Gap(8).Children(func() {
					ui.Text(c, nui.T("What")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text2)
					nui.Seg(c, &rs.what, nui.Opts(client.ReviewUncommitted, nui.T("Uncommitted changes"), client.ReviewBranch, nui.T("Against a branch"), client.ReviewCommit, nui.T("A commit")))
					switch rs.what {
					case client.ReviewBranch:
						ui.TextInput(c.Key("base"), &rs.base).FillWidth().Label(nui.T("Base branch")).Placeholder(nui.T("Base branch"))
					case client.ReviewCommit:
						ui.TextInput(c.Key("commit"), &rs.commit).FillWidth().Font(nui.Mono).AutoFocus().Label(nui.T("Commit")).Placeholder(nui.T("Commit"))
					}
				})
			}
			ui.Column(c).Gap(8).Children(func() {
				ui.Text(c, nui.T("Who")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text2)
				nui.Dropdown(c.Key("who"), &rs.who, whoOptions(d, w, rs.rule), nui.DropdownOpts{Field: true, Placeholder: nui.T("Choose a reviewer")}).FillWidth()
				if rs.who == whoNew {
					if ch := nui.SeatPicker(c.Key("seat"), p, nui.Seat{Agent: rs.seat, Step: true}, nui.SeatOpts{Fill: true}); ch.Action == nui.SeatWrite {
						rs.seat = client.Agent{Program: ch.Program, Model: ch.Model, Status: client.StatusIdle}
					}
					nui.Faint(c, nui.T("It joins the team, reads the folder and changes nothing."))
				}
				if rs.who == whoSelf && !rs.rule && ownReviewCommand(d) == "" {
					nui.Faint(c, nui.T("Its program has no review command: Paddock sends it the diff to review."))
				}
			})
			if rs.rule {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, nui.T("At most")).FontSize(nui.FSSm).TextColor(k.Text2)
					nui.Seg(c, &rs.rounds, nui.Opts("1", "1", "2", "2", "3", "3", "5", "5"))
					ui.Text(c, nui.T("rounds, then it stops and says so")).FontSize(nui.FSSm).TextColor(k.Text2).Shrink(1)
				})
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if rs.rule && rs.had {
					if nui.Btn(c, nui.T("Turn off"), "", nui.BtnGhost, nui.BtnMd).Clicked() {
						rs.open = false
						dropRule(p, d)
					}
					ui.Spacer(c)
				}
				if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
					rs.open = false
				}
				ok := nui.T("Start review")
				if rs.rule {
					ok = nui.T("Save")
				}
				if nui.Btn(c, ok, "", nui.BtnPrimary, nui.BtnMd).Disabled(!ready).Clicked() && ready {
					rs.open = false
					sendReview(p, d, w, *rs)
				}
			})
		})
	})
	if !rs.open {
		st.bg.review = nil
	}
}

// reviewBy is who the sheet chose, as the Hub takes it.
func reviewBy(d *client.SessionDetail, w *client.Workspace, rs reviewSheet) client.ReviewBy {
	switch rs.who {
	case whoSelf:
		return client.ReviewBy{Self: true}
	case whoNew:
		return client.ReviewBy{Program: rs.seat.Program, Model: rs.seat.Model}
	}
	if t := taskOf(d, w); rs.rule && t != nil && t.Advisor != nil && t.Advisor.Session == rs.who {
		return client.ReviewBy{Session: client.ReviewByAdvisor}
	}
	return client.ReviewBy{Session: rs.who}
}

func reviewOps(s client.Source) (client.ReviewOps, error) {
	if r, ok := s.(client.ReviewOps); ok {
		return r, nil
	}
	return nil, client.ErrUnsupported
}

// sendReview asks for the review, or sets the rule.
func sendReview(p *nui.Page, d *client.SessionDetail, w *client.Workspace, rs reviewSheet) {
	id := d.Agent.ID
	by := reviewBy(d, w, rs)
	p.App.Do(func(ctx context.Context, s client.Source) error {
		r, err := reviewOps(s)
		if err != nil {
			return err
		}
		if rs.rule {
			n := 0
			fmt.Sscan(rs.rounds, &n)
			return r.SetReviewRule(ctx, id, client.ReviewRuleInput{By: by, Rounds: n})
		}
		return r.Review(ctx, id, client.ReviewInput{What: rs.what, Base: strings.TrimSpace(rs.base), Commit: strings.TrimSpace(rs.commit), By: by})
	}, func() {
		if rs.rule {
			p.App.Toast(nui.T("The rule is on"))
		}
		p.App.Reload("session:" + id)
	})
}

func dropRule(p *nui.Page, d *client.SessionDetail) {
	id := d.Agent.ID
	p.App.Do(func(ctx context.Context, s client.Source) error {
		r, err := reviewOps(s)
		if err != nil {
			return err
		}
		return r.DropReviewRule(ctx, id)
	}, func() { p.App.Toast(nui.T("The rule is off")) })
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

// ── the card ─────────────────────────────────────────────────

// reviewerName is the name a review card gives its reviewer: a team's own
// role names ("lead", "Reviewer") in the page's language.
func reviewerName(by string) string {
	switch strings.ToLower(by) {
	case "lead":
		return nui.T("Lead")
	case "reviewer":
		return nui.T("Reviewer")
	}
	return by
}

// agentReviewCard is another agent's review: who reviewed, what, its
// findings as it wrote them, and Send back.
func agentReviewCard(c *ui.Context, p *nui.Page, st *state, it *client.Item) {
	k := nui.Tok(c)
	r := it.Review
	head := nui.T("Review by {0}", reviewerName(r.By))
	nui.Card(c).Padding(12, 14).Gap(10).Label(head).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if r.Program != "" {
				nui.Logo(c, programLogo(p.Workspace(), r.Program), r.By, 16)
			} else {
				nui.Icon(c, "magnifyingglass", 13).TextColor(k.AccentInk)
			}
			ui.Text(c, head).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1)
			if r.Model != "" {
				ui.Text(c, client.ModelLabel(nil, r.Model)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(2)
			}
			ui.Spacer(c)
			switch {
			case r.Running:
				ui.Spinner(c).Size(12, 12)
				ui.Text(c, nui.T("Reviewing…")).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
			case r.Error != "":
				ui.Text(c, nui.T("Did not finish")).FontSize(nui.FSXs).TextColor(k.RedFG).Shrink(0)
			case r.Verdict == "approve":
				ui.Text(c, nui.T("Approved")).FontSize(nui.FSXs).FontWeight(600).TextColor(k.GreenFG).Padding(1, 6).Radius(4).Background(k.GreenBG).Shrink(0)
			case r.Verdict == "revise":
				ui.Text(c, nui.T("Changes asked")).FontSize(nui.FSXs).FontWeight(600).TextColor(k.OrangeFG).Padding(1, 6).Radius(4).Background(k.OrangeBG).Shrink(0)
			}
		})
		what := targetText(r.Target)
		if r.Auto && r.Rounds > 0 {
			what = nui.T("Round {0} of {1}", r.Round, r.Rounds)
		}
		if what != "" {
			nui.Faint(c, what)
		}
		switch {
		case r.Error != "":
			// The reviewer's turn failed (an upstream error, out of
			// allowance): no findings, and Retry asks it again.
			plain, _ := nui.PlainError(r.Error)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, nui.T("The review did not finish: {0}", plain)).FontSize(nui.FSSm).TextColor(k.RedFG).Grow(1).Shrink(1).MinWidth(0)
				if r.ID != "" && nui.Btn(c, nui.T("Retry"), "arrow.triangle.2.circlepath", nui.BtnDefault, nui.BtnSm).Shrink(0).
					Tooltip(nui.T("Ask the same reviewer again")).Clicked() {
					retryReview(p, st.id, r.ID)
				}
			})
		case r.Text != "":
			markdown.View(c, r.Text, &st.md)
		}
		if r.Running || r.Error != "" {
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			switch {
			case r.Auto && r.Sent:
				nui.Faint(c, nui.T("Its findings went back to the agent by themselves."))
			case r.Sent:
				nui.Icon(c, "checkmark", 12).TextColor(k.GreenFG)
				nui.Faint(c, nui.T("Sent back"))
			case r.Auto || r.Verdict == "approve" && r.Text == "":
			default:
				ui.Spacer(c)
				if nui.Btn(c, nui.T("Send back"), "arrow.uturn.backward", nui.BtnDefault, nui.BtnSm).
					Tooltip(nui.T("Give the findings to this agent as its next message")).Clicked() {
					sendBack(p, st.id, r.ID)
				}
			}
		})
	})
}

func retryReview(p *nui.Page, id, rid string) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		r, err := reviewOps(s)
		if err != nil {
			return err
		}
		return r.RetryReview(ctx, id, rid)
	}, func() { p.App.Reload("session:" + id) })
}

func sendBack(p *nui.Page, id, rid string) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		r, err := reviewOps(s)
		if err != nil {
			return err
		}
		return r.SendBackReview(ctx, id, rid)
	}, func() { p.App.Reload("session:" + id) })
}
