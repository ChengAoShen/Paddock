package secretary

// The Secretary's work proposals and its marks on the Needs-You queue
// (秘书范围 0.0.22, docs/REPORT-秘书范围-0.0.22.md):
//
//   - propose_retry, propose_review and propose_batch only store a
//     proposal. The person sees each as a card (on the report page and at
//     the end of the Secretary's chat) with 确认 and 取消; only 确认 does
//     it, here on the Hub, and only if what it acts on is as it was when
//     proposed (each step keeps a fingerprint, as propose_plan does):
//     else the card says so and the Secretary proposes again.
//   - triage and snooze need no yes: they only order and fold what the
//     person sees, and the person can undo a snooze. An approval is never
//     snoozed (an agent waits on it).
//
// Dangerous approvals and mode requests are never in a proposal: they
// stay the person's, answered where they are.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"paddock/internal/team"
	"slices"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

const (
	marksKey       = "secretary/marks"
	lastHandledKey = "secretary/last_handled"
	// proposalCap is how many proposals of one kind wait at most: a new
	// one past it drops the oldest (it does not dead-end the Secretary).
	proposalCap = 20
	// readFresh is how recent a session_summary must be for propose_retry.
	readFresh = 30 * time.Minute
)

// Work proposal kinds and step actions.
const (
	WorkRetry  = "retry"
	WorkReview = "review"
	WorkBatch  = "batch"

	StepRetry    = "retry"
	StepReview   = "review"
	StepMessage  = "message"
	StepStop     = "stop"
	StepResume   = "resume"
	StepApproval = "approval"
	// The central control's steps (control.go).
	StepTeam     = "team"
	StepDelegate = "delegate"
	StepGoal     = "goal"
	StepAccept   = "accept"
	StepMerge    = "merge"
)

// ErrWorkStale: what a proposal acts on changed after it was proposed.
var ErrWorkStale = errors.New("情况在提议后变了，请让秘书重新提议")

// WorkProposal is work the Secretary proposes: one retry, one review, or
// a batch of steps; nothing is done until the person confirms it.
type WorkProposal struct {
	ID      string     `json:"id"`
	Kind    string     `json:"kind"` // retry | review | batch
	Title   string     `json:"title,omitempty"`
	Steps   []WorkStep `json:"steps"`
	Reason  string     `json:"reason,omitempty"`
	Created time.Time  `json:"created"`
	// Goal is the Secretary's goal it serves (goals.go): what it
	// starts goes on the goal's work.
	Goal string `json:"goal,omitempty"`
	// Stale: a confirm found something changed (Error says what).
	Stale bool   `json:"stale,omitempty"`
	Error string `json:"error,omitempty"`
}

// WorkStep is one thing a proposal does.
type WorkStep struct {
	Action string `json:"action"` // retry | review | message | stop | resume | approval
	// Session is the agent it acts on, Target its name.
	Session string `json:"session,omitempty"`
	Target  string `json:"target,omitempty"`
	// Text: what a retry tells the agent, or a message's words.
	Text string `json:"text,omitempty"`
	// A review: what (uncommitted, branch, commit), against Base, by
	// ("self", an agent's session id, or a program:model).
	What   string `json:"what,omitempty"`
	Base   string `json:"base,omitempty"`
	By     string `json:"by,omitempty"`
	Commit string `json:"commit,omitempty"`
	// An approval step: the ordinary permission requests and the answer.
	ApprovalIDs []string `json:"approval_ids,omitempty"`
	Decision    string   `json:"decision,omitempty"`
	// A team step: the team to start (StepTeam).
	Team *TeamPlan `json:"team,omitempty"`
	// A goal step: Text is the objective, Check what must pass; Clear
	// stops the agent's goal instead.
	Check string `json:"check,omitempty"`
	Clear bool   `json:"clear,omitempty"`
	// An accept step: the report's id ("t12").
	Report string `json:"report,omitempty"`
	// A merge step: the agents whose work is merged (Names their names)
	// into Session (empty: their team's lead).
	Sessions []string `json:"sessions,omitempty"`
	Names    []string `json:"names,omitempty"`
	// Print is what it acts on as it was when proposed.
	Print string `json:"print,omitempty"`
}

// QueueMark is the Secretary's mark on one Needs-You item: its triage
// (now, today, later, with a note) and how long it is snoozed.
type QueueMark struct {
	Item    string    `json:"item"` // an AttentionItem's id
	Level   string    `json:"level,omitempty"`
	Note    string    `json:"note,omitempty"`
	Snoozed time.Time `json:"snoozed_until,omitzero"`
	Reason  string    `json:"snooze_reason,omitempty"`
	At      time.Time `json:"at"`
}

// Triage levels.
var triageLevels = map[string]bool{"now": true, "today": true, "later": true}

// LastHandled is the last thing done with what the Secretary proposed:
// what it was, how it went, when, and the agent it acted on.
type LastHandled struct {
	What    string    `json:"what"`
	Outcome string    `json:"outcome"`
	Session string    `json:"session,omitempty"`
	At      time.Time `json:"at"`
}

// workArgs are the work tools' arguments.
type workArgs struct {
	Session  string          `json:"session"`
	Text     string          `json:"text"`
	What     string          `json:"what"`
	Base     string          `json:"base"`
	By       string          `json:"by"`
	Commit   string          `json:"commit"`
	Steps    []workStepInput `json:"steps"`
	Title    string          `json:"title"`
	Reason   string          `json:"reason"`
	Item     string          `json:"item"`
	Level    string          `json:"level"`
	Note     string          `json:"note"`
	Until    string          `json:"until"`
	Minutes  int             `json:"minutes"`
	Approval []string        `json:"approval_ids"`
	Decision string          `json:"decision"`
	Goal     string          `json:"goal"`
	controlArgs
}

type workStepInput struct {
	Action      string   `json:"action"`
	Session     string   `json:"session"`
	Text        string   `json:"text"`
	What        string   `json:"what"`
	Base        string   `json:"base"`
	By          string   `json:"by"`
	Commit      string   `json:"commit"`
	ApprovalIDs []string `json:"approval_ids"`
	Decision    string   `json:"decision"`
	controlArgs
}

// secWorkTools are the tools secWorkCall answers.
var secWorkTools = map[string]bool{"propose_retry": true, "propose_review": true, "propose_batch": true, "triage": true, "snooze": true,
	"propose_team": true, "propose_delegate": true, "propose_goal": true, "propose_accept": true, "propose_merge": true}

func (svc *Svc) secWorkCall(me store.Session, tool string, args json.RawMessage) (mcpbus.Result, error) {
	var a workArgs
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return mcpbus.Errorf("bad arguments: %v", err), nil
		}
	}
	switch tool {
	case "triage":
		return svc.secTriage(me.ID, a)
	case "snooze":
		return svc.secSnooze(me.ID, a)
	}
	p := WorkProposal{ID: store.NewID("wp_"), Reason: team.Clip(a.Reason, 300), Created: time.Now().UTC()}
	if p.Reason == "" {
		return mcpbus.Errorf("give a short reason"), nil
	}
	if g := strings.TrimSpace(a.Goal); g != "" {
		if _, ok := svc.goal(g); !ok {
			return mcpbus.Errorf("no goal %q (see list_goals)", g), nil
		}
		p.Goal = g
	}
	var inputs []workStepInput
	switch tool {
	case "propose_retry":
		p.Kind = WorkRetry
		inputs = []workStepInput{{Action: StepRetry, Session: a.Session, Text: a.Text}}
	case "propose_review":
		p.Kind = WorkReview
		inputs = []workStepInput{{Action: StepReview, Session: a.Session, What: a.What, Base: a.Base, By: a.By, Commit: a.Commit}}
	case "propose_batch":
		p.Kind, p.Title = WorkBatch, team.Clip(a.Title, 120)
		inputs = a.Steps
		if len(inputs) < 2 || len(inputs) > 10 {
			return mcpbus.Errorf("a batch has 2 to 10 steps (one thing: propose_retry, propose_review or suggest_action)"), nil
		}
	case "propose_team", "propose_delegate", "propose_goal", "propose_accept", "propose_merge":
		p.Kind = strings.TrimPrefix(tool, "propose_")
		in := workStepInput{Action: p.Kind, Session: a.Session, Text: a.Text, controlArgs: a.controlArgs}
		if p.Kind == StepMerge {
			in.Session = a.Into
		}
		inputs = []workStepInput{in}
	default:
		return mcpbus.Errorf("unknown tool %q", tool), nil
	}
	for _, in := range inputs {
		st, err := svc.workStep(me.ID, in)
		if err != nil {
			return mcpbus.Errorf("%v", err), nil
		}
		p.Steps = append(p.Steps, st)
	}
	dropped, err := svc.addWorkProposal(p)
	if err != nil {
		return mcpbus.Result{}, err
	}
	msg := "proposed (" + p.ID + "): it shows as a card for the person; nothing happens until they press 确认"
	if dropped != "" {
		msg += fmt.Sprintf(" (%d proposals were waiting: the oldest, %s, was dropped)", proposalCap, dropped)
	}
	// A standing grant of the person's may carry it out now.
	if note := svc.runGranted(p); note != "" {
		msg = note
	}
	return mcpbus.Text(msg), nil
}

// workStep checks one step and keeps what it acts on.
func (svc *Svc) workStep(self string, in workStepInput) (WorkStep, error) {
	st := WorkStep{Action: strings.TrimSpace(in.Action), Text: strings.TrimSpace(in.Text)}
	if controlSteps[st.Action] {
		return svc.controlStep(self, st, in) // control.go
	}
	if st.Action == StepApproval {
		d, ok := normAllow(in.Decision)
		if !ok || len(in.ApprovalIDs) == 0 || len(in.ApprovalIDs) > 20 {
			return st, errors.New("an approval step has 1 to 20 approval_ids and a decision of allow or reject")
		}
		st.Decision = d
		for _, id := range in.ApprovalIDs {
			ap, err := svc.secFind(self, id)
			if err != nil {
				return st, err
			}
			if err := proposableApproval(ap); err != nil {
				return st, err
			}
			if !slices.Contains(st.ApprovalIDs, id) {
				st.ApprovalIDs = append(st.ApprovalIDs, id)
			}
		}
		st.Print = strings.Join(st.ApprovalIDs, ",")
		return st, nil
	}
	x, err := svc.secTarget(self, in.Session)
	if err != nil {
		return st, err
	}
	st.Session, st.Target = x.ID, team.FirstNonEmpty(x.Name, x.Title, x.ID)
	switch st.Action {
	case StepRetry:
		if !svc.readSince(x) {
			return st, fmt.Errorf("read session_summary of %s first: say why it failed before proposing to retry", st.Target)
		}
		if st.Text == "" {
			st.Text = "Try again from where you stopped."
		}
	case StepReview:
		st.What, st.Base, st.By, st.Commit = team.FirstNonEmpty(strings.TrimSpace(in.What), team.ReviewUncommitted), strings.TrimSpace(in.Base),
			team.FirstNonEmpty(strings.TrimSpace(in.By), "self"), strings.TrimSpace(in.Commit)
		switch st.What {
		case team.ReviewUncommitted, team.ReviewBranch:
		case team.ReviewCommit:
			if st.Commit == "" {
				return st, errors.New("a review of a commit needs commit")
			}
		default:
			return st, fmt.Errorf("what is uncommitted, branch or commit, not %q", st.What)
		}
		if st.By != "self" && !strings.Contains(st.By, ":") {
			r, err := svc.secTarget(self, st.By)
			if err != nil {
				return st, fmt.Errorf("by: %v (or \"self\", or program:model for a new reviewer)", err)
			}
			st.By = r.ID
		}
	case StepMessage:
		if st.Text == "" || len(st.Text) > 4000 {
			return st, errors.New("a message step needs text of 1 to 4000 bytes")
		}
	case StepStop, StepResume:
	default:
		return st, fmt.Errorf("unknown step %q (retry, review, message, stop, resume or approval)", st.Action)
	}
	st.Print = svc.sessionPrint(x.ID)
	return st, nil
}

// proposableApproval: only an ordinary permission request goes in a
// proposal; dangerous ones and mode requests stay the person's own.
func proposableApproval(a agentd.Approval) error {
	switch {
	case len(a.Danger) > 0:
		return errors.New("refused: the guard flags " + a.ID + " as dangerous; only the person answers it, where it is")
	case a.Type == agentd.ApprovalMode || a.Mode != nil:
		return errors.New("refused: " + a.ID + " asks for another permission mode; only the person answers it")
	case a.Type != agentd.ApprovalPermission:
		return errors.New(a.ID + " is not a permission request: suggest instead")
	}
	return nil
}

// sessionPrint is an agent's state as a proposal sees it: its process,
// its turns, its report and its error. Any of them changing makes a
// proposal on it stale.
func (svc *Svc) sessionPrint(id string) string {
	row, _ := svc.h.Store().Session(id)
	meta, _ := svc.h.Manager().Session(id)
	alive := "down"
	if agents.ProcessAlive(meta.Status) {
		alive = "up"
	}
	h := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%s|%s|%s", alive, meta.Turns, row.ReportStatus, row.ReportSummary, meta.Error))
	return hex.EncodeToString(h[:8])
}

// noteRead records that the Secretary read a session's transcript.
func (svc *Svc) noteRead(id string) {
	svc.mu.Lock()
	if svc.read == nil {
		svc.read = map[string]time.Time{}
	}
	svc.read[id] = time.Now()
	svc.mu.Unlock()
}

// readSince: the Secretary read x's transcript lately, after its last
// change.
func (svc *Svc) readSince(x store.Session) bool {
	svc.mu.Lock()
	at, ok := svc.read[x.ID]
	svc.mu.Unlock()
	return ok && time.Since(at) < readFresh && !at.Before(x.Updated.Add(-time.Second))
}

// ---- the proposals ----

// addWorkProposal keeps p; past the cap the oldest goes (its id is
// returned).
func (svc *Svc) addWorkProposal(p WorkProposal) (string, error) {
	svc.open.Lock()
	defer svc.open.Unlock()
	list := svc.workProposals()
	dropped := ""
	if len(list) >= proposalCap {
		dropped, list = list[0].ID, list[1:]
	}
	return dropped, svc.putWorkProposals(append(list, p))
}

// DecideWorkProposal does (accept) or drops a work proposal. A confirm
// whose agent or approvals changed since does nothing: the card stays
// with why.
func (svc *Svc) DecideWorkProposal(ctx context.Context, id string, accept bool) (SecretaryState, error) {
	return svc.decideWork(ctx, id, accept, agentd.ByPerson)
}

// decideWork is DecideWorkProposal by whoever answered: the person, or a
// standing grant of theirs (agentd.ByGrant: logged as such).
func (svc *Svc) decideWork(ctx context.Context, id string, accept bool, by string) (SecretaryState, error) {
	svc.open.Lock()
	list := svc.workProposals()
	i := slices.IndexFunc(list, func(p WorkProposal) bool { return p.ID == id })
	if i < 0 {
		svc.open.Unlock()
		return svc.Secretary(), team.NotFound(fmt.Errorf("no proposal %s", id))
	}
	p := list[i]
	var err error
	if accept {
		err = svc.checkWork(p)
	}
	if err != nil {
		list[i].Error, list[i].Stale = err.Error(), errors.Is(err, ErrWorkStale)
		_ = svc.putWorkProposals(list)
		svc.open.Unlock()
		return svc.Secretary(), team.Conflict(err)
	}
	list = append(list[:i], list[i+1:]...)
	perr := svc.putWorkProposals(list)
	svc.open.Unlock()
	if !accept {
		svc.noteHandled(LastHandled{What: workTitle(p), Outcome: "dismissed by the person", Session: firstSession(p)})
		return svc.Secretary(), perr
	}
	outcome := svc.applyWork(ctx, p)
	if by == agentd.ByGrant {
		svc.noteGranted(p, outcome)
		outcome = "under a standing grant; " + outcome
	}
	svc.noteHandled(LastHandled{What: workTitle(p), Outcome: outcome, Session: firstSession(p)})
	return svc.Secretary(), perr
}

// checkWork: every step's agent and approvals are as when proposed.
func (svc *Svc) checkWork(p WorkProposal) error {
	if svc.goalPrint(p.Goal) != "" && svc.goalPrint(p.Goal) != GoalActive {
		return fmt.Errorf("%w: its goal is no longer active", ErrWorkStale)
	}
	for _, st := range p.Steps {
		if controlSteps[st.Action] {
			if err := svc.checkControl(st); err != nil {
				return err
			}
			continue
		}
		if st.Action == StepApproval {
			for _, id := range st.ApprovalIDs {
				ap, err := svc.secFind("", id)
				if err != nil {
					return fmt.Errorf("%w: approval %s was answered already", ErrWorkStale, id)
				}
				if err := proposableApproval(ap); err != nil {
					return err
				}
			}
			continue
		}
		if x, err := svc.h.Store().Conversation(st.Session); err != nil || !x.DeletedAt.IsZero() {
			return fmt.Errorf("%w: %s is gone", ErrWorkStale, st.Target)
		}
		if svc.sessionPrint(st.Session) != st.Print {
			return fmt.Errorf("%w: %s moved on", ErrWorkStale, st.Target)
		}
	}
	return nil
}

// applyWork does a confirmed proposal's steps in order and says how it
// went; a step that fails is said, the others still go.
func (svc *Svc) applyWork(ctx context.Context, p WorkProposal) string {
	var done, failed []string
	for _, st := range p.Steps {
		if controlSteps[st.Action] {
			w, err := svc.applyControl(ctx, st)
			if err != nil {
				failed = append(failed, fmt.Sprintf("%s %s: %v", st.Action, stepWho(st), err))
				continue
			}
			svc.linkGoal(p.Goal, w)
			done = append(done, st.Action+" "+stepWho(st))
			continue
		}
		if err := svc.applyStep(ctx, st); err != nil {
			failed = append(failed, fmt.Sprintf("%s %s: %v", st.Action, team.FirstNonEmpty(st.Target, strings.Join(st.ApprovalIDs, ", ")), err))
		} else {
			done = append(done, st.Action+" "+team.FirstNonEmpty(st.Target, strings.Join(st.ApprovalIDs, ", ")))
		}
	}
	out := "confirmed; done: " + strings.Join(done, "; ")
	if len(done) == 0 {
		out = "confirmed; nothing went through"
	}
	if len(failed) > 0 {
		out += "; failed: " + strings.Join(failed, "; ")
	}
	return out
}

func (svc *Svc) applyStep(ctx context.Context, st WorkStep) error {
	switch st.Action {
	case StepApproval:
		dec := acp.AllowOnce
		if st.Decision == "reject" {
			dec = acp.RejectOnce
		}
		for _, id := range st.ApprovalIDs {
			// The person confirmed it: their answer, once (never a rule).
			if err := svc.h.Manager().AnswerWith(ctx, id, agentd.AnswerRequest{Decision: dec}); err != nil {
				return err
			}
		}
		return nil
	case StepStop:
		return svc.h.Manager().Stop(ctx, st.Session)
	case StepResume:
		_, err := svc.h.Manager().Resume(ctx, st.Session)
		return err
	case StepReview:
		req := team.ReviewRequest{What: st.What, Base: st.Base, Commit: st.Commit}
		switch {
		case st.By == "self":
			req.By.Self = true
		case strings.Contains(st.By, ":"):
			req.By.Agent, req.By.Model, _ = strings.Cut(st.By, ":")
		default:
			req.By.Session = st.By
		}
		_, err := svc.h.Review(ctx, st.Session, req)
		return err
	case StepRetry, StepMessage:
		if meta, err := svc.h.Manager().Session(st.Session); err == nil && !agents.ProcessAlive(meta.Status) {
			if _, err := svc.h.Manager().Resume(ctx, st.Session); err != nil {
				return err
			}
		}
		x, err := svc.h.Store().Session(st.Session)
		if err != nil {
			return err
		}
		text := st.Text
		from, name := store.ToHuman, ""
		if st.Action == StepMessage {
			from, name = svc.SecretaryID(), team.SecretaryName // its words, the person's yes
		}
		_, err = svc.h.Send(store.BusMessage{Team: x.Team, From: from, FromName: name, To: x.ID, Kind: "message", Text: text}, []string{x.ID})
		return err
	}
	return fmt.Errorf("unknown step %q", st.Action)
}

func workTitle(p WorkProposal) string {
	if p.Title != "" {
		return p.Kind + ": " + p.Title
	}
	if len(p.Steps) == 1 {
		st := p.Steps[0]
		if controlSteps[st.Action] {
			return st.Action + " " + stepWho(st)
		}
		return st.Action + " " + team.FirstNonEmpty(st.Target, strings.Join(st.ApprovalIDs, ", "))
	}
	return fmt.Sprintf("%s of %d steps", p.Kind, len(p.Steps))
}

func firstSession(p WorkProposal) string {
	for _, st := range p.Steps {
		if st.Session != "" {
			return st.Session
		}
	}
	return ""
}

// ---- last handled ----

func (svc *Svc) noteHandled(l LastHandled) {
	l.At = time.Now().UTC()
	b, _ := json.Marshal(l)
	_ = svc.h.Store().PutKV(lastHandledKey, string(b))
}

func (svc *Svc) lastHandled() *LastHandled {
	v, err := svc.h.Store().GetKV(lastHandledKey)
	if err != nil {
		return nil
	}
	var l LastHandled
	if json.Unmarshal([]byte(v), &l) != nil || l.What == "" {
		return nil
	}
	return &l
}

// lastHandledLine is the brief's line on the last handled item, with how
// its agent is now.
func (svc *Svc) lastHandledLine() string {
	l := svc.lastHandled()
	if l == nil {
		return ""
	}
	line := fmt.Sprintf("Last handled (%s): %s: %s.", l.At.Local().Format("15:04"), l.What, l.Outcome)
	if l.Session != "" {
		if x, err := svc.h.Store().Session(l.Session); err == nil {
			now := svc.h.LiveStatus(x)
			if x.ReportStatus != "" && x.Updated.After(l.At) {
				now += ", reported " + x.ReportStatus + ": " + team.Clip(x.ReportSummary, 160)
			}
			line += " " + team.FirstNonEmpty(x.Name, x.ID) + " is now " + now + "."
		}
	}
	return line
}

// ---- triage and snooze ----

func (svc *Svc) marks() map[string]QueueMark {
	out := map[string]QueueMark{}
	if v, err := svc.h.Store().GetKV(marksKey); err == nil {
		_ = json.Unmarshal([]byte(v), &out)
	}
	return out
}

// liveMarks are the marks on items still in the queue (the others are
// dropped as they are read).
func (svc *Svc) liveMarks() []QueueMark {
	cur := map[string]bool{}
	for _, it := range svc.h.Attention() {
		cur[it.ID] = true
	}
	ms := svc.marks()
	out := []QueueMark{}
	for id, m := range ms {
		if !cur[id] {
			continue
		}
		if !m.Snoozed.IsZero() && time.Now().After(m.Snoozed) {
			m.Snoozed, m.Reason = time.Time{}, ""
		}
		if m.Level == "" && m.Snoozed.IsZero() {
			continue
		}
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b QueueMark) int { return strings.Compare(a.Item, b.Item) })
	return out
}

func (svc *Svc) putMark(item string, f func(m *QueueMark)) error {
	svc.open.Lock()
	defer svc.open.Unlock()
	cur := map[string]bool{}
	for _, it := range svc.h.Attention() {
		cur[it.ID] = true
	}
	ms := svc.marks()
	for id := range ms {
		if !cur[id] {
			delete(ms, id)
		}
	}
	m := ms[item]
	m.Item, m.At = item, time.Now().UTC()
	f(&m)
	if m.Level == "" && m.Snoozed.IsZero() {
		delete(ms, item)
	} else {
		ms[item] = m
	}
	b, _ := json.Marshal(ms)
	return svc.h.Store().PutKV(marksKey, string(b))
}

// queueItem finds a Needs-You item by its id (not the Secretary's own).
func (svc *Svc) queueItem(self, id string) (team.AttentionItem, error) {
	id = strings.TrimSpace(id)
	for _, it := range svc.secAttention(self) {
		if it.ID == id {
			return it, nil
		}
	}
	return team.AttentionItem{}, fmt.Errorf("no item %q in the queue (see attention)", id)
}

func (svc *Svc) secTriage(self string, a workArgs) (mcpbus.Result, error) {
	it, err := svc.queueItem(self, a.Item)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	level := strings.ToLower(strings.TrimSpace(a.Level))
	if !triageLevels[level] {
		return mcpbus.Errorf("level is now, today or later"), nil
	}
	if err := svc.putMark(it.ID, func(m *QueueMark) { m.Level, m.Note = level, team.Clip(a.Note, 200) }); err != nil {
		return mcpbus.Result{}, err
	}
	return mcpbus.Text(fmt.Sprintf("marked %s as %s: the person sees it in that order with your note", it.ID, level)), nil
}

func (svc *Svc) secSnooze(self string, a workArgs) (mcpbus.Result, error) {
	it, err := svc.queueItem(self, a.Item)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	if it.Kind == team.AttentionApproval {
		return mcpbus.Errorf("refused: an approval is never snoozed (an agent waits on it); suggest or triage it instead"), nil
	}
	var until time.Time
	switch {
	case a.Minutes > 0:
		until = time.Now().Add(time.Duration(a.Minutes) * time.Minute)
	case strings.TrimSpace(a.Until) != "":
		loc := time.Local
		if tz := svc.h.TimeZone(); tz != "" {
			if l, err := time.LoadLocation(tz); err == nil {
				loc = l
			}
		}
		until, err = time.ParseInLocation("2006-01-02 15:04", strings.TrimSpace(a.Until), loc)
		if err != nil {
			return mcpbus.Errorf("until is YYYY-MM-DD HH:MM in the person's time zone"), nil
		}
	default:
		return mcpbus.Errorf("say how long: minutes, or until"), nil
	}
	if !until.After(time.Now()) || until.After(time.Now().Add(7*24*time.Hour)) {
		return mcpbus.Errorf("snooze for a time between now and 7 days from now"), nil
	}
	if err := svc.putMark(it.ID, func(m *QueueMark) { m.Snoozed, m.Reason = until.UTC(), team.Clip(a.Reason, 200) }); err != nil {
		return mcpbus.Result{}, err
	}
	return mcpbus.Text(fmt.Sprintf("snoozed %s until %s: it is folded on the report page and left out of your briefs until then; the person can bring it back", it.ID, until.Format("2006-01-02 15:04 MST"))), nil
}

// Unsnooze brings a snoozed item back (the person's undo).
func (svc *Svc) Unsnooze(item string) (SecretaryState, error) {
	err := svc.putMark(item, func(m *QueueMark) { m.Snoozed, m.Reason = time.Time{}, "" })
	return svc.Secretary(), err
}

// snoozed is the set of items snoozed now.
func (svc *Svc) snoozed() map[string]bool {
	out := map[string]bool{}
	for id, m := range svc.marks() {
		if !m.Snoozed.IsZero() && time.Now().Before(m.Snoozed) {
			out[id] = true
		}
	}
	return out
}

// ---- API ----

// POST   /v1/secretary/work-proposals/{id}   {accept}: confirm (do) or cancel
// DELETE /v1/secretary/snooze/{item}         bring a snoozed item back
func (svc *Svc) workRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/secretary/work-proposals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Accept bool `json:"accept"`
		}
		if !team.Decode(w, r, &req) {
			return
		}
		st, err := svc.DecideWorkProposal(context.WithoutCancel(r.Context()), r.PathValue("id"), req.Accept)
		team.Reply(w, st, err)
	})
	mux.HandleFunc("DELETE /v1/secretary/snooze/{item}", func(w http.ResponseWriter, r *http.Request) {
		st, err := svc.Unsnooze(r.PathValue("item"))
		team.Reply(w, st, err)
	})
}
