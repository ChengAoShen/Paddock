package team

// Review (审查): one action, "look at these changes", whoever looks.
//
//   - The person asks for it on a conversation (POST /v1/sessions/{id}/review):
//     WHAT (the uncommitted changes, against a branch, one commit) and WHO:
//     the agent itself, another agent of its team, or a new reviewer agent of
//     a program and model chosen. The agent itself runs its program's own
//     review command where the program lists one (Codex /review, Claude Code
//     /code-review); else, and for another agent, Paddock sends the diff and
//     a short brief marked "[Paddock review]". Another agent's findings come
//     back as a review card in the author's conversation; "Send back" (POST
//     …/review/{rid}/send) gives them to the author as its next message.
//   - A rule on a team's agent (Settings.Reviews): when it reports done, X
//     reviews, at most N rounds. It runs in the done gate the advisor's
//     review used (advisor.go reviewGate, reviewed): revise holds the
//     report and the findings go back by themselves; after N rounds the
//     report goes through, marked, and the conversation says so. The
//     advisor's old switch "Review the work before it is reported done" is
//     this rule with the advisor as X (AdvisorConfig.ReviewDone is kept on
//     the wire and mapped onto the rule; migrateReviews moves old teams).

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/proc"
	"paddock/internal/store"
)

// ReviewMarker starts every message Paddock gives an agent about a review.
const ReviewMarker = "[Paddock review]"

// What a review looks at.
const (
	ReviewUncommitted = "uncommitted"
	ReviewBranch      = "branch"
	ReviewCommit      = "commit"
)

// ByAdvisor is a rule's reviewer when it is the team's advisor.
const ByAdvisor = "advisor"

const (
	reviewKey        = "review/" // + review id: reviewRecord
	reviewDiffMax    = 60000
	defaultRuleRound = 2
)

// ReviewBy is who reviews: the agent itself ("self"), an agent of the team
// (its session id, or "advisor"), or a new reviewer of Agent on Model
// ({"agent", "model"}).
type ReviewBy struct {
	Self    bool
	Session string
	Agent   string
	Model   string
}

func (b *ReviewBy) UnmarshalJSON(raw []byte) error {
	*b = ReviewBy{}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if s == "self" {
			b.Self = true
		} else {
			b.Session = s
		}
		return nil
	}
	var o struct {
		Agent string `json:"agent"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(raw, &o); err != nil {
		return errors.New(`by is "self", a session id or {"agent", "model"}`)
	}
	b.Agent, b.Model = o.Agent, o.Model
	return nil
}

func (b ReviewBy) MarshalJSON() ([]byte, error) {
	switch {
	case b.Self:
		return json.Marshal("self")
	case b.Session != "":
		return json.Marshal(b.Session)
	}
	return json.Marshal(map[string]string{"agent": b.Agent, "model": b.Model})
}

// ReviewRequest asks for one review of a conversation's changes.
type ReviewRequest struct {
	What   string   `json:"what,omitempty"`   // uncommitted (default), branch, commit
	Base   string   `json:"base,omitempty"`   // what=branch: the branch to compare with (default main)
	Commit string   `json:"commit,omitempty"` // what=commit
	By     ReviewBy `json:"by"`
	// Note is what the reviewer should look at besides the changes (an
	// automatic rule's words and what fired it).
	Note string `json:"note,omitempty"`
}

// ReviewStarted is what a review request answers at once.
type ReviewStarted struct {
	ID string `json:"id,omitempty"` // the review card's (another agent's review)
	// Reviewer is the session that reviews (the author itself for self).
	Reviewer string `json:"reviewer"`
	// Command is the program's own command sent (self), if any.
	Command string `json:"command,omitempty"`
}

// reviewRecord is a review by another agent as the Hub keeps it (kv), for
// Send back.
type reviewRecord struct {
	ID       string    `json:"id"`
	Author   string    `json:"author"`
	Reviewer string    `json:"reviewer"`
	Name     string    `json:"name"` // the reviewer's, as the card shows it
	Agent    string    `json:"agent,omitempty"`
	Model    string    `json:"model,omitempty"`
	Target   string    `json:"target"`
	Status   string    `json:"status"` // running, done, failed
	Text     string    `json:"text,omitempty"`
	Verdict  string    `json:"verdict,omitempty"`
	Error    string    `json:"error,omitempty"`
	Sent     bool      `json:"sent,omitempty"`
	Auto     bool      `json:"auto,omitempty"` // a rule's: its findings went back by themselves
	Round    int       `json:"round,omitempty"`
	Rounds   int       `json:"rounds,omitempty"`
	Time     time.Time `json:"time"`
	// Req is what was asked (Retry asks it again of the same reviewer);
	// nil for a rule's review (Retry then looks at the uncommitted
	// changes).
	Req *ReviewRequest `json:"req,omitempty"`
}

// ReviewRule is "完成后由 X 审查，最多 N 轮" on a team's agent.
type ReviewRule struct {
	// Of is the agent it is on (a session id); "" is every working agent
	// of the team.
	Of string `json:"of,omitempty"`
	// By is the reviewer: "advisor", an agent's session id, or "" while
	// a reviewer of Agent on Model is still to be started (at the first
	// review; By is then its id).
	By     string `json:"by,omitempty"`
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Rounds int    `json:"rounds,omitempty"`
}

// ReviewRuleSpec sets a rule: by as a review request's (not "self").
type ReviewRuleSpec struct {
	By     ReviewBy `json:"by"`
	Rounds int      `json:"rounds,omitempty"`
}

func (s ReviewRuleSpec) rule(of string) ReviewRule {
	r := ReviewRule{Of: of, By: s.By.Session, Agent: s.By.Agent, Model: s.By.Model, Rounds: s.Rounds}
	if r.Rounds <= 0 {
		r.Rounds = defaultRuleRound
	}
	return r
}

func reviewID() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return "rv-" + hex.EncodeToString(b[:])
}

// ---- the rule ----

func readRules(m map[string]json.RawMessage) []ReviewRule {
	var rs []ReviewRule
	_ = json.Unmarshal(m["reviews"], &rs)
	return rs
}

func writeRules(m map[string]json.RawMessage, rs []ReviewRule) {
	if len(rs) == 0 {
		delete(m, "reviews")
		return
	}
	m["reviews"], _ = json.Marshal(rs)
}

// putRule sets the rule on of ("" the whole team), replacing its own.
func (svc *reviewSvc) putRule(team string, r ReviewRule) error {
	return svc.h.updateSettings(team, func(m map[string]json.RawMessage) {
		rs := slices.DeleteFunc(readRules(m), func(x ReviewRule) bool { return x.Of == r.Of })
		writeRules(m, append(rs, r))
	})
}

// dropRule takes the rule on of away.
func (svc *reviewSvc) dropRule(team, of string) error {
	return svc.h.updateSettings(team, func(m map[string]json.RawMessage) {
		writeRules(m, slices.DeleteFunc(readRules(m), func(x ReviewRule) bool { return x.Of == of }))
	})
}

// syncAdvisorRule makes the team-wide rule by the advisor follow the
// advisor's switch (on: the rule with its rounds; off: none) and keeps the
// switch itself off in the settings: the rule is what is kept. Called with
// the settings being written (putAdvisor).
func syncAdvisorRule(m map[string]json.RawMessage, c *AdvisorConfig) {
	rs := readRules(m)
	byAdv := func(x ReviewRule) bool { return x.By == ByAdvisor }
	switch {
	case c == nil:
		rs = slices.DeleteFunc(rs, byAdv)
	case c.ReviewDone:
		rounds := c.Rounds
		if rounds <= 0 {
			rounds = defaultReviewRounds
		}
		if i := slices.IndexFunc(rs, func(x ReviewRule) bool { return x.Of == "" }); i >= 0 && rs[i].By == ByAdvisor {
			rs[i].Rounds = rounds
		} else if i < 0 {
			rs = append(rs, ReviewRule{By: ByAdvisor, Rounds: rounds})
		}
	default:
		rs = slices.DeleteFunc(rs, func(x ReviewRule) bool { return byAdv(x) && x.Of == "" })
	}
	writeRules(m, rs)
}

// migrateReviews moves a team's advisor switch "Review the work before it
// is reported done", as older Hubs kept it, onto the rule. Idempotent.
func (svc *reviewSvc) migrateReviews(team string) {
	a := svc.h.settings(team).Advisor
	if a == nil || !a.ReviewDone {
		return
	}
	c := *a
	if err := svc.h.putAdvisor(team, &c); err != nil {
		svc.h.log.Warn("review rule migration", "team", team, "err", err)
	}
}

// ReviewRules are a team's rules.
func (svc *reviewSvc) ReviewRules(team string) []ReviewRule {
	svc.migrateReviews(team)
	return svc.h.settings(team).Reviews
}

// ruleFor is the rule that reviews me's done reports: its own, else the
// team's.
func (svc *reviewSvc) ruleFor(me store.Session) (ReviewRule, bool) {
	if me.Team == "" {
		return ReviewRule{}, false
	}
	var team *ReviewRule
	for _, r := range svc.ReviewRules(me.Team) {
		switch r.Of {
		case me.ID:
			return r, true
		case "":
			team = &r
		}
	}
	if team == nil {
		return ReviewRule{}, false
	}
	// The team's rule is on its working agents: not on the reviewer itself.
	if team.By == me.ID || team.By == ByAdvisor && me.Kind == store.KindAdvisor {
		return ReviewRule{}, false
	}
	return *team, true
}

// SetReviewRule puts the rule on a team's agent (session) or, with of "",
// on all its working agents.
func (svc *reviewSvc) SetReviewRule(ctx context.Context, session string, spec ReviewRuleSpec) (ReviewRule, error) {
	me, err := svc.h.db.Session(session)
	if err != nil {
		return ReviewRule{}, notFound(fmt.Errorf("no session %s", session))
	}
	if spec.By.Self {
		return ReviewRule{}, badRequest(errors.New("an agent does not review its own done report: choose another"))
	}
	me = svc.h.ensureTeam(me)
	r := spec.rule(me.ID)
	switch {
	case r.By == ByAdvisor:
		if _, ok := svc.h.advisorOf(me.Team); !ok {
			return r, badRequest(errors.New("the team has no advisor"))
		}
	case r.By != "":
		x, err := svc.h.db.Session(r.By)
		if err != nil || x.ID == me.ID {
			return r, badRequest(fmt.Errorf("no reviewer %s", r.By))
		}
	case r.Agent == "":
		return r, badRequest(errors.New("by whom?"))
	}
	if err := svc.putRule(me.Team, r); err != nil {
		return r, err
	}
	svc.h.addPrefix(me.ID, "[Paddock team] "+reviewNote(svc.reviewerName(me.Team, r), r.Rounds))
	svc.h.teamEvent(me.Team, "review", map[string]string{"kind": "rule", "session": me.ID})
	return r, nil
}

// DropReviewRule takes the rule off a team's agent.
func (svc *reviewSvc) DropReviewRule(session string) error {
	me, err := svc.h.db.Session(session)
	if err != nil || me.Team == "" {
		return notFound(fmt.Errorf("no rule on %s", session))
	}
	return svc.dropRule(me.Team, me.ID)
}

// reviewNote is what an agent with a rule is told.
func reviewNote(by string, rounds int) string {
	return fmt.Sprintf("When you report done, %s reviews your changes first: if it asks for changes, the report is held and its findings come to you as a %s message; revise, then report done again (at most %d reviews).", by, ReviewMarker, rounds)
}

func (svc *reviewSvc) reviewerName(team string, r ReviewRule) string {
	switch {
	case r.By == ByAdvisor:
		return "the team's advisor"
	case r.By != "":
		if x, err := svc.h.db.Session(r.By); err == nil {
			return fmt.Sprintf("%q (%s)", label(x), x.Agent)
		}
	}
	return "a reviewer (" + r.Agent + ")"
}

// ruleReview runs a rule's review of me's done report by an agent (not the
// advisor: consultNow does that one) and returns its answer.
func (svc *reviewSvc) ruleReview(ctx context.Context, me store.Session, r ReviewRule, summary string) consultAnswer {
	reviewer, err := svc.ruleReviewer(ctx, me, r)
	if err != nil {
		return consultAnswer{Err: err}
	}
	target, diff := "its changes", ""
	if stat, d := svc.h.workDiff(me.ID); stat != "" {
		diff = stat + "\n\n```diff\n" + d + "\n```"
	}
	extra := "It reports its task done with this summary:\n\n" + capText(strings.TrimSpace(summary), consultExtraMax)
	text, model, err := svc.askReviewer(ctx, me, reviewer, target, diff, extra)
	a := consultAnswer{Model: model, Err: err}
	a.Text, a.Verdict = splitVerdict(text)
	return a
}

// ruleReviewer is the rule's reviewer session, started now when the rule
// names a program.
func (svc *reviewSvc) ruleReviewer(ctx context.Context, me store.Session, r ReviewRule) (store.Session, error) {
	if r.By != "" {
		return svc.h.db.Session(r.By)
	}
	x, err := svc.newReviewer(ctx, me, r.Agent, r.Model)
	if err != nil {
		return x, err
	}
	r.By = x.ID
	_ = svc.putRule(me.Team, r)
	return x, nil
}

// overruledReviewMark is what a report made after a rule's last round says.
const overruledReviewMark = "reported over the reviewer's objection"

// ruleCard shows a rule's review in the author's conversation: its
// findings went back by themselves (when it asked for changes).
func (svc *reviewSvc) ruleCard(me store.Session, r ReviewRule, a consultAnswer, round, rounds int) {
	if r.By == "" { // started for this review: the rule has it now
		if now, ok := svc.ruleFor(me); ok {
			r = now
		}
	}
	rec := reviewRecord{ID: reviewID(), Author: me.ID, Reviewer: r.By, Name: svc.reviewerLabel(r), Model: a.Model, Target: "its done report",
		Status: "done", Text: a.Text, Verdict: a.Verdict, Auto: true, Sent: a.Verdict == "revise", Round: round, Rounds: rounds, Time: time.Now().UTC()}
	if x, err := svc.h.db.Session(r.By); err == nil {
		rec.Agent = x.Agent
	}
	if a.Err != nil {
		rec.Status, rec.Error = "failed", a.Err.Error()
	}
	svc.putReview(rec)
	svc.reviewCard(rec)
}

func (svc *reviewSvc) reviewerLabel(r ReviewRule) string {
	if x, err := svc.h.db.Session(r.By); err == nil {
		return label(x)
	}
	return firstNonEmpty(r.Agent, "Reviewer")
}

// teamRuleNote is the note of the team's rule for a brief, when the rule
// is by an agent (advisorNote says the advisor's).
func (svc *reviewSvc) teamRuleNote(team string) string {
	for _, r := range svc.ReviewRules(team) {
		if r.Of == "" && r.By != ByAdvisor {
			return reviewNote(svc.reviewerName(team, r), r.Rounds)
		}
	}
	return ""
}

// ---- one review ----

// Review asks for one review of session's changes (the action; the rules
// "review" kind calls it too).
func (svc *reviewSvc) Review(ctx context.Context, session string, req ReviewRequest) (ReviewStarted, error) {
	me, err := svc.h.db.Session(session)
	if err != nil {
		return ReviewStarted{}, notFound(fmt.Errorf("no session %s", session))
	}
	meta, err := svc.h.m.Session(session)
	if err != nil {
		return ReviewStarted{}, notFound(err)
	}
	switch req.What {
	case "", ReviewUncommitted:
		req.What = ReviewUncommitted
	case ReviewBranch:
		req.Base = firstNonEmpty(strings.TrimSpace(req.Base), "main")
	case ReviewCommit:
		if req.Commit = strings.TrimSpace(req.Commit); req.Commit == "" {
			return ReviewStarted{}, badRequest(errors.New("which commit?"))
		}
	default:
		return ReviewStarted{}, badRequest(fmt.Errorf("what is uncommitted, branch or commit, not %q", req.What))
	}
	if req.By.Session == session {
		req.By = ReviewBy{Self: true}
	}
	if req.By.Self {
		return svc.selfReview(ctx, me, meta, req)
	}
	target, diff, err := svc.reviewDiff(ctx, me, meta, req)
	if err != nil {
		return ReviewStarted{}, err
	}
	var reviewer store.Session
	switch {
	case req.By.Session == ByAdvisor:
		c, ok := svc.h.advisorOf(me.Team)
		if !ok {
			return ReviewStarted{}, badRequest(errors.New("the team has no advisor"))
		}
		reviewer, err = svc.h.db.Session(c.Session)
	case req.By.Session != "":
		reviewer, err = svc.h.db.Session(req.By.Session)
		if err != nil {
			err = badRequest(fmt.Errorf("no reviewer %s", req.By.Session))
		}
	case req.By.Agent != "":
		reviewer, err = svc.newReviewer(ctx, me, req.By.Agent, req.By.Model)
	default:
		err = badRequest(errors.New("by whom?"))
	}
	if err != nil {
		return ReviewStarted{}, err
	}
	rq := req
	rec := reviewRecord{ID: reviewID(), Author: me.ID, Reviewer: reviewer.ID, Name: label(reviewer), Agent: reviewer.Agent,
		Model: reviewer.Model, Target: target, Time: time.Now().UTC(), Req: &rq}
	svc.startReview(me, reviewer, rec, diff, req.Note)
	return ReviewStarted{ID: rec.ID, Reviewer: reviewer.ID}, nil
}

// startReview shows rec's card as running and has reviewer look at diff;
// the card then shows its findings, or that the review did not finish
// (the reviewer's turn failed: an upstream error, out of allowance), with
// Retry, never such a turn's text as findings.
func (svc *reviewSvc) startReview(me, reviewer store.Session, rec reviewRecord, diff, note string) {
	rec.Status, rec.Text, rec.Verdict, rec.Error, rec.Sent = "running", "", "", "", false
	svc.putReview(rec)
	svc.reviewCard(rec)
	svc.h.bg.Add(1)
	go func() {
		defer svc.h.bg.Done()
		text, model, err := svc.askReviewer(svc.h.ctx, me, reviewer, rec.Target, diff, note)
		rec.Model = firstNonEmpty(model, rec.Model)
		if err != nil {
			rec.Status, rec.Error = "failed", err.Error()
		} else {
			rec.Status = "done"
			rec.Text, rec.Verdict = splitVerdict(text)
		}
		svc.putReview(rec)
		svc.reviewCard(rec)
	}()
}

// RetryReview asks a review that did not finish again, of the same
// reviewer, on the same card.
func (svc *reviewSvc) RetryReview(ctx context.Context, session, id string) error {
	rec, ok := svc.review(id)
	if !ok || rec.Author != session {
		return notFound(fmt.Errorf("no review %s", id))
	}
	if rec.Status != "failed" {
		return conflict(errors.New("only a review that did not finish can be tried again"))
	}
	me, err := svc.h.db.Session(session)
	if err != nil {
		return notFound(err)
	}
	meta, err := svc.h.m.Session(session)
	if err != nil {
		return notFound(err)
	}
	reviewer, err := svc.h.db.Session(rec.Reviewer)
	if err != nil {
		return conflict(fmt.Errorf("the reviewer %s is gone", rec.Name))
	}
	req := ReviewRequest{What: ReviewUncommitted}
	if rec.Req != nil {
		req = *rec.Req
	}
	target, diff, err := svc.reviewDiff(ctx, me, meta, req)
	if err != nil {
		return err
	}
	rec.Target, rec.Auto, rec.Round, rec.Rounds = target, false, 0, 0
	svc.startReview(me, reviewer, rec, diff, req.Note)
	return nil
}

// SendBack gives a review's findings to its author as its next message
// (queued behind a turn running).
func (svc *reviewSvc) SendBack(ctx context.Context, session, id string) error {
	rec, ok := svc.review(id)
	if !ok || rec.Author != session {
		return notFound(fmt.Errorf("no review %s", id))
	}
	if rec.Status != "done" {
		return conflict(errors.New("the review has not finished"))
	}
	if err := svc.wakeUp(ctx, session); err != nil {
		return err
	}
	text := fmt.Sprintf("%s Findings of %s's review of %s:\n\n%s\n\nAddress what needs changing; say briefly what you changed and what you leave, and why.",
		ReviewMarker, rec.Name, rec.Target, firstNonEmpty(rec.Text, "(no findings)"))
	if err := svc.h.m.Prompt(ctx, session, agentd.PromptRequest{Origin: agentd.OriginReview, Text: text}); err != nil {
		return err
	}
	rec.Sent = true
	svc.putReview(rec)
	svc.reviewCard(rec)
	return nil
}

// selfReview: the agent reviews its own changes, with its program's own
// command where it has one, else with Paddock's brief.
func (svc *reviewSvc) selfReview(ctx context.Context, me store.Session, meta agentd.Meta, req ReviewRequest) (ReviewStarted, error) {
	if err := svc.wakeUp(ctx, me.ID); err != nil {
		return ReviewStarted{}, err
	}
	if cmd := ownReviewCommand(meta, svc.commandsOf(me.ID), req); cmd != "" {
		return ReviewStarted{Reviewer: me.ID, Command: cmd}, svc.h.m.Prompt(ctx, me.ID, agentd.PromptRequest{Text: cmd})
	}
	target, diff, err := svc.reviewDiff(ctx, me, meta, req)
	if err != nil {
		return ReviewStarted{}, err
	}
	text := reviewBrief("", "you", target, diff, "", req.Note) +
		"\n\nThese are your own changes: review them as a stranger would, and fix nothing yet."
	return ReviewStarted{Reviewer: me.ID}, svc.h.m.Prompt(ctx, me.ID, agentd.PromptRequest{Text: text})
}

// ownReviewCommand is the program's own review command for req, when it
// has one: Codex's /review (Paddock's driver takes it whether listed or
// not), Claude Code's /code-review where it lists it.
func ownReviewCommand(meta agentd.Meta, cmds []string, req ReviewRequest) string {
	has := func(n string) bool { return slices.Contains(cmds, n) }
	switch meta.Agent {
	case "codex":
		if meta.Driver != "native" && !has("review") {
			return ""
		}
		switch req.What {
		case ReviewBranch:
			return "/review-branch " + req.Base
		case ReviewCommit:
			return "/review-commit " + req.Commit
		}
		return "/review"
	case "claude":
		if !has("code-review") {
			return ""
		}
		switch req.What {
		case ReviewBranch:
			return "/code-review " + req.Base
		case ReviewCommit:
			return "" // a commit is not one of its targets: Paddock's brief
		}
		return "/code-review"
	}
	return ""
}

// commandsOf are the commands the session's program last listed.
func (svc *reviewSvc) commandsOf(id string) []string {
	evs := svc.h.readLog(id)
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Kind != agentd.EventUpdate {
			continue
		}
		var n struct {
			Update struct {
				Kind     string `json:"sessionUpdate"`
				Commands []struct {
					Name string `json:"name"`
				} `json:"availableCommands"`
			} `json:"update"`
		}
		if json.Unmarshal(evs[i].Data, &n) != nil || n.Update.Kind != "available_commands_update" {
			continue
		}
		out := make([]string, len(n.Update.Commands))
		for j, c := range n.Update.Commands {
			out[j] = strings.TrimPrefix(c.Name, "/")
		}
		return out
	}
	return nil
}

// newReviewer starts a reviewer agent beside me: of its team (made when me
// has none), in me's folder, read-only (plan mode).
func (svc *reviewSvc) newReviewer(ctx context.Context, me store.Session, agent, model string) (store.Session, error) {
	meta, err := svc.h.m.Session(me.ID)
	if err != nil {
		return store.Session{}, err
	}
	if _, ok := findAgent(svc.h.m.Agents(), agent); !ok && agentd.IsLocalNode(meta.Node) {
		return store.Session{}, badRequest(fmt.Errorf("unknown agent %q (available: %s)", agent, svc.h.agentList()))
	}
	me = svc.h.ensureTeam(me)
	create := agentd.CreateRequest{Agent: agent, Model: model, Dir: meta.Dir, Node: firstNonEmpty(meta.Node, "local"),
		Mode: agentd.ModePlan, Title: "Reviewer", Settings: &agentcfg.Settings{Instructions: reviewerBrief()}}
	create.FollowMeta(meta) // its models the way the author reaches its own
	row, _, err := svc.h.spawn(ctx, spawnReq{create: create,
		row: store.Session{Team: me.Team, Parent: me.ID, Role: "reviewer", Name: "Reviewer", Origin: "review", NameSource: store.NameSystem,
			DelegatedBy: store.ToHuman}})
	return row, err
}

// reviewerBrief is a reviewer agent's system prompt.
func reviewerBrief() string {
	return "You review other agents' changes in a Paddock team. Each request starts with " + ReviewMarker +
		": the changes as a diff and what to look for. Read files as you need; never change anything. Answer with your findings, most important first, each with its file and line and what to change, concretely and briefly; no praise, no repeating the diff. Answer in the language of the task."
}

// reviewBrief is the message that asks for a review.
func reviewBrief(token, author, target, diff, task, extra string) string {
	var b strings.Builder
	b.WriteString(ReviewMarker)
	if token != "" {
		b.WriteString(" " + token)
	}
	fmt.Fprintf(&b, " — review %s: %s. Do not change any file.\n", author, target)
	if task != "" {
		b.WriteString("\n## The task\n\n" + capText(task, consultTaskMax) + "\n")
	}
	if diff != "" {
		b.WriteString("\n## The changes\n\n" + diff + "\n")
	} else {
		b.WriteString("\nPaddock sees no changes: look in the folder yourself.\n")
	}
	if extra != "" {
		b.WriteString("\n## Notes\n\n" + extra + "\n")
	}
	b.WriteString("\n## What to do\n\nLook for correctness bugs, missed requirements and risks. List your findings, most important first, each with its file and line and what to change; say plainly when nothing must change. Be brief. As the very last line write the verdict alone: `VERDICT: approve` when nothing must change, else `VERDICT: revise`.")
	return b.String()
}

// askReviewer gives reviewer the brief for me's changes and waits for its
// answer; it returns the answer and the reviewer's model.
func (svc *reviewSvc) askReviewer(ctx context.Context, me, reviewer store.Session, target, diff, extra string) (string, string, error) {
	if c, ok := svc.h.advisorOf(me.Team); ok && c.Session == reviewer.ID {
		mu := svc.h.advLock(me.Team) // the advisor answers one at a time
		mu.Lock()
		defer mu.Unlock()
	}
	if err := svc.wakeUp(ctx, reviewer.ID); err != nil {
		return "", reviewer.Model, err
	}
	token := reviewID()
	who := fmt.Sprintf("the changes of %q (%s)", label(me), describe(me))
	if err := svc.h.m.Prompt(ctx, reviewer.ID, agentd.PromptRequest{Origin: agentd.OriginReview, Text: reviewBrief(token, who, target, diff, svc.taskOf(me), extra)}); err != nil {
		return "", reviewer.Model, err
	}
	text, err := svc.h.awaitAnswer(ctx, reviewer.ID, token)
	model := reviewer.Model
	if m, e := svc.h.m.Session(reviewer.ID); e == nil && m.Model != "" {
		model = m.Model
	}
	return text, model, err
}

// wakeUp resumes a conversation that is not running.
func (svc *reviewSvc) wakeUp(ctx context.Context, id string) error {
	meta, err := svc.h.m.Session(id)
	if err != nil {
		return notFound(err)
	}
	if !agents.ProcessAlive(meta.Status) {
		if _, err := svc.h.m.Resume(ctx, id); err != nil {
			return fmt.Errorf("could not start %s: %w", id, err)
		}
	}
	return nil
}

// taskOf is the task me works on.
func (svc *reviewSvc) taskOf(me store.Session) string {
	if me.TaskText != "" || me.Team == "" {
		return me.TaskText
	}
	if t, err := svc.h.db.Team(me.Team); err == nil {
		if tk, err := svc.h.db.Task(t.Task); err == nil {
			return firstNonEmpty(tk.Description, tk.Title)
		}
	}
	return ""
}

// reviewDiff is what req looks at, in words and as a diff with its stat.
// On the Hub's machine git gives it; elsewhere only the conversation's own
// changes (since its first checkpoint) can be had.
func (svc *reviewSvc) reviewDiff(ctx context.Context, me store.Session, meta agentd.Meta, req ReviewRequest) (target, diff string, err error) {
	switch req.What {
	case ReviewBranch:
		target = "the changes against " + req.Base
	case ReviewCommit:
		target = "commit " + req.Commit
	default:
		target = "the uncommitted changes"
	}
	if !agentd.IsLocalNode(meta.Node) {
		if req.What != ReviewUncommitted {
			return target, "", badRequest(errors.New("on another machine only the conversation's own changes can be sent to another agent"))
		}
		stat, d := svc.h.workDiff(me.ID)
		if stat == "" {
			return target, "", badRequest(errors.New("no changes to review"))
		}
		return target, stat + "\n\n```diff\n" + d + "\n```", nil
	}
	d, err := gitDiff(ctx, meta.Dir, req)
	if err != nil {
		return target, "", badRequest(err)
	}
	if strings.TrimSpace(d) == "" {
		return target, "", badRequest(errors.New("no changes to review"))
	}
	return target, statLines(diffStat(d)) + "\n\n```diff\n" + capText(strings.TrimRight(d, "\n"), reviewDiffMax) + "\n```", nil
}

// gitDiff is the patch req looks at in dir: the uncommitted changes (new
// files too), the changes since the branch's merge base, or one commit.
func gitDiff(ctx context.Context, dir string, req ReviewRequest) (string, error) {
	git := func(ok1 bool, args ...string) (string, error) {
		cmd := proc.Hide(exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...))
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		var ee *exec.ExitError
		if err != nil && !(ok1 && errors.As(err, &ee) && ee.ExitCode() == 1) {
			return "", fmt.Errorf("git %s: %s", args[0], firstNonEmpty(strings.TrimSpace(errb.String()), err.Error()))
		}
		return out.String(), nil
	}
	switch req.What {
	case ReviewCommit:
		return git(false, "show", "--format=commit %H%n%n%B", req.Commit)
	case ReviewBranch:
		base, err := git(false, "merge-base", req.Base, "HEAD")
		if err != nil {
			return "", err
		}
		return git(false, "diff", strings.TrimSpace(base))
	}
	d, err := git(false, "diff", "HEAD")
	if err != nil {
		return "", err
	}
	news, _ := git(false, "ls-files", "--others", "--exclude-standard")
	for i, f := range strings.Fields(news) {
		if i == 50 || len(d) > reviewDiffMax {
			break
		}
		nd, err := git(true, "diff", "--no-index", "--", "/dev/null", f)
		if err == nil {
			d += nd
		}
	}
	return d, nil
}

// ---- records and the card ----

func (svc *reviewSvc) putReview(r reviewRecord) {
	b, _ := json.Marshal(r)
	_ = svc.h.db.PutKV(reviewKey+r.ID, string(b))
}

func (svc *reviewSvc) review(id string) (reviewRecord, bool) {
	var r reviewRecord
	v, err := svc.h.db.GetKV(reviewKey + id)
	if err != nil || json.Unmarshal([]byte(v), &r) != nil {
		return r, false
	}
	return r, true
}

// reviewCard puts (or updates, by its id) the review card in the author's
// conversation: a notice carrying "review".
func (svc *reviewSvc) reviewCard(r reviewRecord) {
	msg := "Review by " + r.Name
	svc.h.m.Publish(r.Author, agentd.EventNotice, map[string]any{"message": msg, "review": map[string]any{
		"id": r.ID, "by": r.Name, "session": r.Reviewer, "agent": r.Agent, "model": r.Model, "target": r.Target,
		"status": r.Status, "text": r.Text, "verdict": r.Verdict, "error": r.Error, "sent": r.Sent, "auto": r.Auto,
		"round": r.Round, "rounds": r.Rounds}})
}

// ---- endpoints ----

// reviewRoutes:
//
//	POST   /v1/sessions/{id}/review             ReviewRequest → ReviewStarted
//	POST   /v1/sessions/{id}/review/{rid}/send  Send back: the findings as the author's next message
//	POST   /v1/sessions/{id}/review/{rid}/retry a review that did not finish, again (same reviewer)
//	PUT    /v1/sessions/{id}/review-rule        ReviewRuleSpec: the rule on this agent
//	DELETE /v1/sessions/{id}/review-rule        take it off
//	GET    /v1/teams/{id}/reviews               the team's rules
func (svc *reviewSvc) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/sessions/{id}/review", func(w http.ResponseWriter, r *http.Request) {
		var req ReviewRequest
		if !decode(w, r, &req) {
			return
		}
		v, err := svc.Review(context.WithoutCancel(r.Context()), r.PathValue("id"), req)
		reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/review/{rid}/send", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, svc.SendBack(context.WithoutCancel(r.Context()), r.PathValue("id"), r.PathValue("rid")))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/review/{rid}/retry", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, svc.RetryReview(context.WithoutCancel(r.Context()), r.PathValue("id"), r.PathValue("rid")))
	})
	mux.HandleFunc("PUT /v1/sessions/{id}/review-rule", func(w http.ResponseWriter, r *http.Request) {
		var spec ReviewRuleSpec
		if !decode(w, r, &spec) {
			return
		}
		v, err := svc.SetReviewRule(context.WithoutCancel(r.Context()), r.PathValue("id"), spec)
		reply(w, v, err)
	})
	mux.HandleFunc("DELETE /v1/sessions/{id}/review-rule", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]bool{"ok": true}, svc.DropReviewRule(r.PathValue("id")))
	})
	mux.HandleFunc("GET /v1/teams/{id}/reviews", func(w http.ResponseWriter, r *http.Request) {
		rs := svc.ReviewRules(r.PathValue("id"))
		if rs == nil {
			rs = []ReviewRule{}
		}
		reply(w, rs, nil)
	})
}

// reviewSvc manages review rules and review runs.
type reviewSvc struct {
	h *Hub
}

func newReviewSvc(h *Hub) *reviewSvc {
	return &reviewSvc{h: h}
}

// ReviewRules are a team's rules.
func (h *Hub) ReviewRules(team string) []ReviewRule {
	return h.reviews.ReviewRules(team)
}

// SetReviewRule puts the rule on a team's agent (session) or, with of "",
// on all its working agents.
func (h *Hub) SetReviewRule(ctx context.Context, session string, spec ReviewRuleSpec) (ReviewRule, error) {
	return h.reviews.SetReviewRule(ctx, session, spec)
}

// DropReviewRule takes the rule off a team's agent.
func (h *Hub) DropReviewRule(session string) error {
	return h.reviews.DropReviewRule(session)
}

// Review asks for one review of session's changes (the action; the rules
// "review" kind calls it too).
func (h *Hub) Review(ctx context.Context, session string, req ReviewRequest) (ReviewStarted, error) {
	return h.reviews.Review(ctx, session, req)
}

// RetryReview asks a review that did not finish again, of the same
// reviewer, on the same card.
func (h *Hub) RetryReview(ctx context.Context, session, id string) error {
	return h.reviews.RetryReview(ctx, session, id)
}

// SendBack gives a review's findings to its author as its next message
// (queued behind a turn running).
func (h *Hub) SendBack(ctx context.Context, session, id string) error {
	return h.reviews.SendBack(ctx, session, id)
}
