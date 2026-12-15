package advisor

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
	"paddock/internal/team"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/hubtext"
	"paddock/internal/proc"
	"paddock/internal/store"
)

const (
	reviewKey     = "review/" // + review id: reviewRecord
	reviewDiffMax = 60000
)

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
	Req *team.ReviewRequest `json:"req,omitempty"`
}

func reviewID() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return "rv-" + hex.EncodeToString(b[:])
}

// ---- the rule ----

// ruleFor is the rule that reviews me's done reports: its own, else the
// team's.
func (svc *Svc) ruleFor(me store.Session) (team.ReviewRule, bool) {
	if me.Team == "" {
		return team.ReviewRule{}, false
	}
	var teamRule *team.ReviewRule
	for _, r := range svc.h.ReviewRules(me.Team) {
		switch r.Of {
		case me.ID:
			return r, true
		case "":
			teamRule = &r
		}
	}
	if teamRule == nil {
		return team.ReviewRule{}, false
	}
	// The team's rule is on its working agents: not on the reviewer itself.
	if teamRule.By == me.ID || teamRule.By == team.ByAdvisor && me.Kind == store.KindAdvisor {
		return team.ReviewRule{}, false
	}
	return *teamRule, true
}

// SetReviewRule puts the rule on a team's agent (session) or, with of "",
// on all its working agents.
func (svc *Svc) SetReviewRule(ctx context.Context, session string, spec team.ReviewRuleSpec) (team.ReviewRule, error) {
	me, err := svc.h.Store().Session(session)
	if err != nil {
		return team.ReviewRule{}, team.NotFound(fmt.Errorf("no session %s", session))
	}
	if spec.By.Self {
		return team.ReviewRule{}, team.BadRequest(errors.New("an agent does not review its own done report: choose another"))
	}
	me = svc.h.EnsureTeam(me)
	r := spec.Rule(me.ID)
	switch {
	case r.By == team.ByAdvisor:
		if _, ok := svc.h.AdvisorOf(me.Team); !ok {
			return r, team.BadRequest(errors.New("the team has no advisor"))
		}
	case r.By != "":
		x, err := svc.h.Store().Session(r.By)
		if err != nil || x.ID == me.ID {
			return r, team.BadRequest(fmt.Errorf("no reviewer %s", r.By))
		}
	case r.Agent == "":
		return r, team.BadRequest(errors.New("by whom?"))
	}
	if err := svc.h.PutRule(me.Team, r); err != nil {
		return r, err
	}
	svc.h.AddPrefix(me.ID, "[Paddock team] "+team.ReviewNote(svc.h.ReviewerName(me.Team, r), r.Rounds))
	svc.h.TeamEvent(me.Team, "review", map[string]string{"kind": "rule", "session": me.ID})
	return r, nil
}

// DropReviewRule takes the rule off a team's agent.
func (svc *Svc) DropReviewRule(session string) error {
	me, err := svc.h.Store().Session(session)
	if err != nil || me.Team == "" {
		return team.NotFound(fmt.Errorf("no rule on %s", session))
	}
	return svc.h.DropRule(me.Team, me.ID)
}

// ruleReview runs a rule's review of me's done report by an agent (not the
// advisor: consultNow does that one) and returns its answer.
func (svc *Svc) ruleReview(ctx context.Context, me store.Session, r team.ReviewRule, summary string) consultAnswer {
	reviewer, err := svc.ruleReviewer(ctx, me, r)
	if err != nil {
		return consultAnswer{Err: err}
	}
	target, diff := "its changes", ""
	if stat, d := svc.workDiff(me.ID); stat != "" {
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
func (svc *Svc) ruleReviewer(ctx context.Context, me store.Session, r team.ReviewRule) (store.Session, error) {
	if r.By != "" {
		return svc.h.Store().Session(r.By)
	}
	x, err := svc.newReviewer(ctx, me, r.Agent, r.Model)
	if err != nil {
		return x, err
	}
	r.By = x.ID
	_ = svc.h.PutRule(me.Team, r)
	return x, nil
}

// overruledReviewMark is what a report made after a rule's last round says.
const overruledReviewMark = hubtext.OverruledReviewer

// ruleCard shows a rule's review in the author's conversation: its
// findings went back by themselves (when it asked for changes).
func (svc *Svc) ruleCard(me store.Session, r team.ReviewRule, a consultAnswer, round, rounds int) {
	if r.By == "" { // started for this review: the rule has it now
		if now, ok := svc.ruleFor(me); ok {
			r = now
		}
	}
	rec := reviewRecord{ID: reviewID(), Author: me.ID, Reviewer: r.By, Name: svc.reviewerLabel(r), Model: a.Model, Target: "its done report",
		Status: "done", Text: a.Text, Verdict: a.Verdict, Auto: true, Sent: a.Verdict == "revise", Round: round, Rounds: rounds, Time: time.Now().UTC()}
	if x, err := svc.h.Store().Session(r.By); err == nil {
		rec.Agent = x.Agent
	}
	if a.Err != nil {
		rec.Status, rec.Error = "failed", a.Err.Error()
	}
	svc.putReview(rec)
	svc.reviewCard(rec)
}

func (svc *Svc) reviewerLabel(r team.ReviewRule) string {
	if x, err := svc.h.Store().Session(r.By); err == nil {
		return team.Label(x)
	}
	return team.FirstNonEmpty(r.Agent, "Reviewer")
}

// ---- one review ----

// Review asks for one review of session's changes (the action; the rules
// "review" kind calls it too).
func (svc *Svc) Review(ctx context.Context, session string, req team.ReviewRequest) (team.ReviewStarted, error) {
	me, err := svc.h.Store().Session(session)
	if err != nil {
		return team.ReviewStarted{}, team.NotFound(fmt.Errorf("no session %s", session))
	}
	meta, err := svc.h.Manager().Session(session)
	if err != nil {
		return team.ReviewStarted{}, team.NotFound(err)
	}
	switch req.What {
	case "", team.ReviewUncommitted:
		req.What = team.ReviewUncommitted
	case team.ReviewBranch:
		req.Base = team.FirstNonEmpty(strings.TrimSpace(req.Base), "main")
	case team.ReviewCommit:
		if req.Commit = strings.TrimSpace(req.Commit); req.Commit == "" {
			return team.ReviewStarted{}, team.BadRequest(errors.New("which commit?"))
		}
	default:
		return team.ReviewStarted{}, team.BadRequest(fmt.Errorf("what is uncommitted, branch or commit, not %q", req.What))
	}
	if req.By.Session == session {
		req.By = team.ReviewBy{Self: true}
	}
	if req.By.Self {
		return svc.selfReview(ctx, me, meta, req)
	}
	target, diff, err := svc.reviewDiff(ctx, me, meta, req)
	if err != nil {
		return team.ReviewStarted{}, err
	}
	var reviewer store.Session
	switch {
	case req.By.Session == team.ByAdvisor:
		c, ok := svc.h.AdvisorOf(me.Team)
		if !ok {
			return team.ReviewStarted{}, team.BadRequest(errors.New("the team has no advisor"))
		}
		reviewer, err = svc.h.Store().Session(c.Session)
	case req.By.Session != "":
		reviewer, err = svc.h.Store().Session(req.By.Session)
		if err != nil {
			err = team.BadRequest(fmt.Errorf("no reviewer %s", req.By.Session))
		}
	case req.By.Agent != "":
		reviewer, err = svc.newReviewer(ctx, me, req.By.Agent, req.By.Model)
	default:
		err = team.BadRequest(errors.New("by whom?"))
	}
	if err != nil {
		return team.ReviewStarted{}, err
	}
	rq := req
	rec := reviewRecord{ID: reviewID(), Author: me.ID, Reviewer: reviewer.ID, Name: team.Label(reviewer), Agent: reviewer.Agent,
		Model: reviewer.Model, Target: target, Time: time.Now().UTC(), Req: &rq}
	svc.startReview(me, reviewer, rec, diff, req.Note)
	return team.ReviewStarted{ID: rec.ID, Reviewer: reviewer.ID}, nil
}

// startReview shows rec's card as running and has reviewer look at diff;
// the card then shows its findings, or that the review did not finish
// (the reviewer's turn failed: an upstream error, out of allowance), with
// Retry, never such a turn's text as findings.
func (svc *Svc) startReview(me, reviewer store.Session, rec reviewRecord, diff, note string) {
	rec.Status, rec.Text, rec.Verdict, rec.Error, rec.Sent = "running", "", "", "", false
	svc.putReview(rec)
	svc.reviewCard(rec)
	svc.h.Go(func() {
		text, model, err := svc.askReviewer(svc.h.Context(), me, reviewer, rec.Target, diff, note)
		rec.Model = team.FirstNonEmpty(model, rec.Model)
		if err != nil {
			rec.Status, rec.Error = "failed", err.Error()
		} else {
			rec.Status = "done"
			rec.Text, rec.Verdict = splitVerdict(text)
		}
		svc.putReview(rec)
		svc.reviewCard(rec)
	})
}

// RetryReview asks a review that did not finish again, of the same
// reviewer, on the same card.
func (svc *Svc) RetryReview(ctx context.Context, session, id string) error {
	rec, ok := svc.review(id)
	if !ok || rec.Author != session {
		return team.NotFound(fmt.Errorf("no review %s", id))
	}
	if rec.Status != "failed" {
		return team.Conflict(errors.New("only a review that did not finish can be tried again"))
	}
	me, err := svc.h.Store().Session(session)
	if err != nil {
		return team.NotFound(err)
	}
	meta, err := svc.h.Manager().Session(session)
	if err != nil {
		return team.NotFound(err)
	}
	reviewer, err := svc.h.Store().Session(rec.Reviewer)
	if err != nil {
		return team.Conflict(fmt.Errorf("the reviewer %s is gone", rec.Name))
	}
	req := team.ReviewRequest{What: team.ReviewUncommitted}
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
func (svc *Svc) SendBack(ctx context.Context, session, id string) error {
	rec, ok := svc.review(id)
	if !ok || rec.Author != session {
		return team.NotFound(fmt.Errorf("no review %s", id))
	}
	if rec.Status != "done" {
		return team.Conflict(errors.New("the review has not finished"))
	}
	if err := svc.wakeUp(ctx, session); err != nil {
		return err
	}
	text := fmt.Sprintf("%s Findings of %s's review of %s:\n\n%s\n\nAddress what needs changing; say briefly what you changed and what you leave, and why.",
		team.ReviewMarker, rec.Name, rec.Target, team.FirstNonEmpty(rec.Text, "(no findings)"))
	if err := svc.h.Manager().Prompt(ctx, session, agentd.PromptRequest{Origin: agentd.OriginReview, Text: text}); err != nil {
		return err
	}
	rec.Sent = true
	svc.putReview(rec)
	svc.reviewCard(rec)
	return nil
}

// selfReview: the agent reviews its own changes, with its program's own
// command where it has one, else with Paddock's brief.
func (svc *Svc) selfReview(ctx context.Context, me store.Session, meta agentd.Meta, req team.ReviewRequest) (team.ReviewStarted, error) {
	if err := svc.wakeUp(ctx, me.ID); err != nil {
		return team.ReviewStarted{}, err
	}
	if cmd := ownReviewCommand(meta, svc.commandsOf(me.ID), req); cmd != "" {
		return team.ReviewStarted{Reviewer: me.ID, Command: cmd}, svc.h.Manager().Prompt(ctx, me.ID, agentd.PromptRequest{Text: cmd})
	}
	target, diff, err := svc.reviewDiff(ctx, me, meta, req)
	if err != nil {
		return team.ReviewStarted{}, err
	}
	text := reviewBrief("", "you", target, diff, "", req.Note) +
		"\n\nThese are your own changes: review them as a stranger would, and fix nothing yet."
	return team.ReviewStarted{Reviewer: me.ID}, svc.h.Manager().Prompt(ctx, me.ID, agentd.PromptRequest{Text: text})
}

// ownReviewCommand is the program's own review command for req, when it
// has one: Codex's /review (Paddock's driver takes it whether listed or
// not), Claude Code's /code-review where it lists it.
func ownReviewCommand(meta agentd.Meta, cmds []string, req team.ReviewRequest) string {
	has := func(n string) bool { return slices.Contains(cmds, n) }
	switch meta.Agent {
	case "codex":
		switch req.What {
		case team.ReviewBranch:
			return "/review-branch " + req.Base
		case team.ReviewCommit:
			return "/review-commit " + req.Commit
		}
		return "/review"
	case "claude":
		if !has("code-review") {
			return ""
		}
		switch req.What {
		case team.ReviewBranch:
			return "/code-review " + req.Base
		case team.ReviewCommit:
			return "" // a commit is not one of its targets: Paddock's brief
		}
		return "/code-review"
	}
	return ""
}

// commandsOf are the commands the session's program last listed.
func (svc *Svc) commandsOf(id string) []string {
	// the log a line at a time, keeping the last list (a log is tens of MB)
	var out []string
	_ = svc.h.EachLog(id, 0, func(e agentd.Event) bool {
		if e.Kind != agentd.EventUpdate || !bytes.Contains(e.Data, []byte("available_commands_update")) {
			return true
		}
		var n struct {
			Update struct {
				Kind     string `json:"sessionUpdate"`
				Commands []struct {
					Name string `json:"name"`
				} `json:"availableCommands"`
			} `json:"update"`
		}
		if json.Unmarshal(e.Data, &n) != nil || n.Update.Kind != "available_commands_update" {
			return true
		}
		out = make([]string, len(n.Update.Commands))
		for j, c := range n.Update.Commands {
			out[j] = strings.TrimPrefix(c.Name, "/")
		}
		return true
	})
	return out
}

// newReviewer starts a reviewer agent beside me: of its team (made when me
// has none), in me's folder, read-only (plan mode).
func (svc *Svc) newReviewer(ctx context.Context, me store.Session, agent, model string) (store.Session, error) {
	meta, err := svc.h.Manager().Session(me.ID)
	if err != nil {
		return store.Session{}, err
	}
	if _, ok := team.FindAgent(svc.h.Manager().Agents(), agent); !ok && agentd.IsLocalNode(meta.Node) {
		return store.Session{}, team.BadRequest(fmt.Errorf("unknown agent %q (available: %s)", agent, svc.h.AgentList()))
	}
	me = svc.h.EnsureTeam(me)
	create := agentd.CreateRequest{Agent: agent, Model: model, Dir: meta.Dir, Node: team.FirstNonEmpty(meta.Node, "local"),
		Mode: agentd.ModePlan, Title: "Reviewer", Settings: &agentcfg.Settings{Instructions: reviewerBrief()}}
	create.FollowMeta(meta) // its models the way the author reaches its own
	row, _, err := svc.h.Spawn(ctx, team.SpawnRequest{Create: create,
		Row: store.Session{Team: me.Team, Parent: me.ID, Role: "reviewer", Name: "Reviewer", Origin: "review", NameSource: store.NameSystem,
			DelegatedBy: store.ToHuman}})
	return row, err
}

// reviewerBrief is a reviewer agent's system prompt.
func reviewerBrief() string {
	return "You review other agents' changes in a Paddock team. Each request starts with " + team.ReviewMarker +
		": the changes as a diff and what to look for. Read files as you need; never change anything. Answer with your findings, most important first, each with its file and line and what to change, concretely and briefly; no praise, no repeating the diff. Answer in the language of the task."
}

// reviewBrief is the message that asks for a review.
func reviewBrief(token, author, target, diff, task, extra string) string {
	var b strings.Builder
	b.WriteString(team.ReviewMarker)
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
func (svc *Svc) askReviewer(ctx context.Context, me, reviewer store.Session, target, diff, extra string) (string, string, error) {
	if c, ok := svc.h.AdvisorOf(me.Team); ok && c.Session == reviewer.ID {
		mu := svc.advLock(me.Team) // the advisor answers one at a time
		mu.Lock()
		defer mu.Unlock()
	}
	if err := svc.wakeUp(ctx, reviewer.ID); err != nil {
		return "", reviewer.Model, err
	}
	token := reviewID()
	who := fmt.Sprintf("the changes of %q (%s)", team.Label(me), team.Describe(me))
	if err := svc.h.Manager().Prompt(ctx, reviewer.ID, agentd.PromptRequest{Origin: agentd.OriginReview, Text: reviewBrief(token, who, target, diff, svc.taskOf(me), extra)}); err != nil {
		return "", reviewer.Model, err
	}
	text, err := svc.awaitAnswer(ctx, reviewer.ID, token)
	model := reviewer.Model
	if m, e := svc.h.Manager().Session(reviewer.ID); e == nil && m.Model != "" {
		model = m.Model
	}
	return text, model, err
}

// wakeUp resumes a conversation that is not running.
func (svc *Svc) wakeUp(ctx context.Context, id string) error {
	meta, err := svc.h.Manager().Session(id)
	if err != nil {
		return team.NotFound(err)
	}
	if !agents.ProcessAlive(meta.Status) {
		if _, err := svc.h.Manager().Resume(ctx, id); err != nil {
			return fmt.Errorf("could not start %s: %w", id, err)
		}
	}
	return nil
}

// taskOf is the task me works on.
func (svc *Svc) taskOf(me store.Session) string {
	if me.TaskText != "" || me.Team == "" {
		return me.TaskText
	}
	if t, err := svc.h.Store().Team(me.Team); err == nil {
		if tk, err := svc.h.Store().Task(t.TaskID()); err == nil {
			return team.FirstNonEmpty(tk.Description, tk.Title)
		}
	}
	return ""
}

// reviewDiff is what req looks at, in words and as a diff with its stat.
// On the Hub's machine git gives it; elsewhere only the conversation's own
// changes (since its first checkpoint) can be had.
func (svc *Svc) reviewDiff(ctx context.Context, me store.Session, meta agentd.Meta, req team.ReviewRequest) (target, diff string, err error) {
	switch req.What {
	case team.ReviewBranch:
		target = "the changes against " + req.Base
	case team.ReviewCommit:
		target = "commit " + req.Commit
	default:
		target = "the uncommitted changes"
	}
	if !agentd.IsLocalNode(meta.Node) {
		if req.What != team.ReviewUncommitted {
			return target, "", team.BadRequest(errors.New("on another machine only the conversation's own changes can be sent to another agent"))
		}
		stat, d := svc.workDiff(me.ID)
		if stat == "" {
			return target, "", team.BadRequest(errors.New("no changes to review"))
		}
		return target, stat + "\n\n```diff\n" + d + "\n```", nil
	}
	d, err := gitDiff(ctx, meta.Dir, req)
	if err != nil {
		return target, "", team.BadRequest(err)
	}
	if strings.TrimSpace(d) == "" {
		return target, "", team.BadRequest(errors.New("no changes to review"))
	}
	return target, statLines(team.DiffStat(d)) + "\n\n```diff\n" + capText(strings.TrimRight(d, "\n"), reviewDiffMax) + "\n```", nil
}

// gitDiff is the patch req looks at in dir: the uncommitted changes (new
// files too), the changes since the branch's merge base, or one commit.
func gitDiff(ctx context.Context, dir string, req team.ReviewRequest) (string, error) {
	git := func(ok1 bool, args ...string) (string, error) {
		cmd := proc.Hide(exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...))
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		var ee *exec.ExitError
		if err != nil && !(ok1 && errors.As(err, &ee) && ee.ExitCode() == 1) {
			return "", fmt.Errorf("git %s: %s", args[0], team.FirstNonEmpty(strings.TrimSpace(errb.String()), err.Error()))
		}
		return out.String(), nil
	}
	switch req.What {
	case team.ReviewCommit:
		return git(false, "show", "--format=commit %H%n%n%B", req.Commit)
	case team.ReviewBranch:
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

func (svc *Svc) putReview(r reviewRecord) {
	b, _ := json.Marshal(r)
	_ = svc.h.Store().PutKV(reviewKey+r.ID, string(b))
}

func (svc *Svc) review(id string) (reviewRecord, bool) {
	var r reviewRecord
	v, err := svc.h.Store().GetKV(reviewKey + id)
	if err != nil || json.Unmarshal([]byte(v), &r) != nil {
		return r, false
	}
	return r, true
}

// reviewCard puts (or updates, by its id) the review card in the author's
// conversation: a notice carrying "review".
func (svc *Svc) reviewCard(r reviewRecord) {
	msg := "Review by " + r.Name
	svc.h.Manager().Publish(r.Author, agentd.EventNotice, map[string]any{"message": msg, "review": map[string]any{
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
func (svc *Svc) routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/sessions/{id}/review", func(w http.ResponseWriter, r *http.Request) {
		var req team.ReviewRequest
		if !team.Decode(w, r, &req) {
			return
		}
		v, err := svc.Review(context.WithoutCancel(r.Context()), r.PathValue("id"), req)
		team.Reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/review/{rid}/send", func(w http.ResponseWriter, r *http.Request) {
		team.Reply(w, map[string]bool{"ok": true}, svc.SendBack(context.WithoutCancel(r.Context()), r.PathValue("id"), r.PathValue("rid")))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/review/{rid}/retry", func(w http.ResponseWriter, r *http.Request) {
		team.Reply(w, map[string]bool{"ok": true}, svc.RetryReview(context.WithoutCancel(r.Context()), r.PathValue("id"), r.PathValue("rid")))
	})
	mux.HandleFunc("PUT /v1/sessions/{id}/review-rule", func(w http.ResponseWriter, r *http.Request) {
		var spec team.ReviewRuleSpec
		if !team.Decode(w, r, &spec) {
			return
		}
		v, err := svc.SetReviewRule(context.WithoutCancel(r.Context()), r.PathValue("id"), spec)
		team.Reply(w, v, err)
	})
	mux.HandleFunc("DELETE /v1/sessions/{id}/review-rule", func(w http.ResponseWriter, r *http.Request) {
		team.Reply(w, map[string]bool{"ok": true}, svc.DropReviewRule(r.PathValue("id")))
	})
	mux.HandleFunc("GET /v1/teams/{id}/reviews", func(w http.ResponseWriter, r *http.Request) {
		rs := svc.h.ReviewRules(r.PathValue("id"))
		if rs == nil {
			rs = []team.ReviewRule{}
		}
		team.Reply(w, rs, nil)
	})
}
