package client

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"
)

// The secretary (秘书): one standing conversation per Hub with an agent
// that oversees every team for the person (internal/team secretary.go).
// Its conversation is an ordinary session (Session works for it), of no
// team and in no list; Workspace.Secretary says how it is.

// What the secretary may do (Secretary.Act).
const (
	SecretaryAdvise = "advise" // suggestions only
	SecretaryAnswer = "answer" // and answer routine approvals and questions
)

// SecretarySettings are Settings › Secretary.
type SecretarySettings struct {
	Enabled bool `json:"enabled"`
	// Agent is the agent program, Model its model ("" its default).
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	// Effort is its reasoning effort ("" the program's default).
	Effort string `json:"effort,omitempty"`
	// Act is SecretaryAdvise or SecretaryAnswer; Control lets it stop and
	// resume agents.
	Act     string `json:"act"`
	Control bool   `json:"control,omitempty"`
	// Brief hands it what newly needs the person, at most HourlyCap
	// times an hour.
	Brief     bool `json:"brief"`
	HourlyCap int  `json:"hourly_cap"`
	// Lang is the app's language: it answers in it.
	Lang string `json:"lang,omitempty"`
	// Grants are the standing grants: kinds of its proposals it carries
	// out itself, each up to so many in 24 hours (none by default).
	Grants GrantSet `json:"grants"`
}

// Standing grant kinds, in Settings' order: start covers starting a team
// and giving an agent a task.
var GrantKinds = []string{"start", "goal", "accept", "retry", "review", "merge"}

// GrantScopeReviewers narrows an accept grant to reviewers' reports.
const GrantScopeReviewers = "reviewers"

// GrantSet is the standing grants (secretary.StandingGrant, a list on the
// wire) as one comparable value: each kind's daily allowance (0: not
// granted), and whether accept covers only reviewers' reports.
type GrantSet struct {
	PerDay          [6]int // by GrantKinds
	AcceptReviewers bool
}

// Of is kind's daily allowance (0: not granted).
func (g GrantSet) Of(kind string) int {
	if i := slices.Index(GrantKinds, kind); i >= 0 {
		return g.PerDay[i]
	}
	return 0
}

// With is g with kind's allowance n.
func (g GrantSet) With(kind string, n int) GrantSet {
	if i := slices.Index(GrantKinds, kind); i >= 0 {
		g.PerDay[i] = max(n, 0)
	}
	return g
}

// Any: some kind is granted.
func (g GrantSet) Any() bool { return g.PerDay != [6]int{} }

type grantWire struct {
	Kind   string `json:"kind"`
	PerDay int    `json:"per_day"`
	Scope  string `json:"scope,omitempty"`
}

func (g GrantSet) MarshalJSON() ([]byte, error) {
	out := []grantWire{}
	for i, k := range GrantKinds {
		if n := g.PerDay[i]; n > 0 {
			w := grantWire{Kind: k, PerDay: n}
			if k == "accept" && g.AcceptReviewers {
				w.Scope = GrantScopeReviewers
			}
			out = append(out, w)
		}
	}
	return json.Marshal(out)
}

func (g *GrantSet) UnmarshalJSON(b []byte) error {
	var in []grantWire
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	*g = GrantSet{}
	for _, w := range in {
		*g = g.With(w.Kind, w.PerDay)
		if w.Kind == "accept" && w.Scope == GrantScopeReviewers {
			g.AcceptReviewers = true
		}
	}
	return nil
}

// GrantedAction is one proposal a standing grant carried out.
type GrantedAction struct {
	At       time.Time `json:"at"`
	Proposal string    `json:"proposal"`
	Kinds    []string  `json:"kinds"`
	Units    int       `json:"units"`
	What     string    `json:"what"`
	Outcome  string    `json:"outcome"`
}

// Goal states and risks (SecretaryGoal).
const (
	GoalActive  = "active" // and GoalDone, done
	GoalDropped = "dropped"
	GoalSoon    = "soon"
	GoalLate    = "late"
)

// SecretaryGoal mirrors secretary.SecretaryGoal: a goal the Secretary drives.
type SecretaryGoal struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Check       string     `json:"check,omitempty"`
	Deadline    time.Time  `json:"deadline,omitzero"`
	Project     string     `json:"project,omitempty"`
	ProjectName string     `json:"project_name,omitempty"`
	Status      string     `json:"status"`
	By          string     `json:"by"`
	Work        []GoalWork `json:"work"`
	Update      string     `json:"update,omitempty"`
	Updated     time.Time  `json:"updated"`
	Created     time.Time  `json:"created"`
	Risk        string     `json:"risk,omitempty"`
}

// GoalWork is a team or an agent on a goal, with its last report.
type GoalWork struct {
	Session  string    `json:"session,omitempty"`
	Team     string    `json:"team,omitempty"`
	Name     string    `json:"name,omitempty"`
	TaskID   string    `json:"task_id,omitempty"`
	Status   string    `json:"status,omitempty"`
	Report   string    `json:"report,omitempty"`
	Summary  string    `json:"summary,omitempty"`
	Reported time.Time `json:"reported,omitzero"`
}

// GoalInput is a goal the person gives the Secretary: from its widget, or
// 交给秘书 on a task (Task) or a conversation (Session).
type GoalInput struct {
	Title    string    `json:"title"`
	Check    string    `json:"check,omitempty"`
	Deadline time.Time `json:"deadline,omitzero"`
	Project  string    `json:"project,omitempty"`
	Task     string    `json:"task,omitempty"`
	Session  string    `json:"session,omitempty"`
}

// GoalPatch is the person's change to a goal (its status).
type GoalPatch struct {
	Status string `json:"status,omitempty"`
}

// ActiveGoals are the goals the Secretary drives now.
func (s *Secretary) ActiveGoals() []SecretaryGoal {
	if s == nil {
		return nil
	}
	var out []SecretaryGoal
	for _, g := range s.Goals {
		if g.Status == GoalActive {
			out = append(out, g)
		}
	}
	return out
}

// Secretary is how the secretary is.
type Secretary struct {
	SecretarySettings
	// Session is its conversation ("" before it first starts), Status that
	// session's.
	Session   string `json:"session,omitempty"`
	Status    string `json:"status,omitempty"`
	AgentName string `json:"agent_name,omitempty"`
	// Subscription: the quota pool has a subscription account. Without
	// one the Hub refuses to turn it on, so the switch is greyed with
	// "add a subscription" (docs/SPEC-界面.md §8). nil from a Hub older
	// than the field: nothing is greyed then.
	Subscription *bool `json:"subscription,omitempty"`
	// Billing is how the pool would pay for it: "plan" a subscription,
	// "key" API keys only (billed per token: turning it on says what it
	// costs, KeyOnly), "" not known.
	Billing string `json:"billing,omitempty"`
	// Notes is its NOTES.md (its memory), in its folder Dir.
	Dir   string `json:"dir,omitempty"`
	Notes string `json:"notes,omitempty"`
	// NotesPreview is the start of NOTES.md.
	NotesPreview string `json:"notes_preview,omitempty"`
	// Last is the last thing it said, at LastTime; Unread how many of its
	// replies the person has not seen.
	Last     string    `json:"last,omitempty"`
	LastTime time.Time `json:"last_time,omitzero"`
	Unread   int       `json:"unread,omitempty"`
	// Briefs is how many briefings it had this hour.
	Briefs    int                    `json:"briefs,omitempty"`
	Actions   []SecretaryAction      `json:"actions,omitempty"`
	Proposals []ApprovalRuleProposal `json:"proposals,omitempty"`
	// PlanProposals are plan changes it proposed: cards in its chat with
	// 确认 / 取消; only 确认 writes.
	PlanProposals []PlanProposal `json:"plan_proposals,omitempty"`
	// WorkProposals are the retries, reviews and batches it proposed:
	// cards with 确认 / 取消; only 确认 does them, on the Hub.
	WorkProposals []WorkProposal `json:"work_proposals,omitempty"`
	// Marks are its triage and snoozes on the Needs-You queue, by item.
	Marks []QueueMark `json:"marks,omitempty"`
	// LastHandled is the last of its proposals the person decided.
	LastHandled *LastHandled `json:"last_handled,omitempty"`
	// Goals are the goals it drives, the active first; Granted what its
	// standing grants carried out in the last 24 hours, newest first;
	// GrantsUsed how much of each grant's allowance that used.
	Goals      []SecretaryGoal `json:"goals,omitempty"`
	Granted    []GrantedAction `json:"granted,omitempty"`
	GrantsUsed map[string]int  `json:"grants_used,omitempty"`
}

// WorkProposal mirrors secretary.WorkProposal: a retry, a review or a batch
// of steps the secretary proposes.
type WorkProposal struct {
	ID      string     `json:"id"`
	Kind    string     `json:"kind"` // retry | review | batch
	Title   string     `json:"title,omitempty"`
	Steps   []WorkStep `json:"steps"`
	Reason  string     `json:"reason,omitempty"`
	Created time.Time  `json:"created"`
	Stale   bool       `json:"stale,omitempty"`
	Error   string     `json:"error,omitempty"`
	// Goal is the Secretary's goal it serves.
	Goal string `json:"goal,omitempty"`
}

// TeamPlan is a team the Secretary proposes (a team step).
type TeamPlan struct {
	Project     string         `json:"project"`
	ProjectName string         `json:"project_name,omitempty"`
	Title       string         `json:"title,omitempty"`
	Template    string         `json:"template"`
	Lead        TeamPlanSeat   `json:"lead"`
	Workers     []TeamPlanSeat `json:"workers,omitempty"`
	Task        string         `json:"task"`
}

// TeamPlanSeat is one member of a TeamPlan: its program and model.
type TeamPlanSeat struct {
	Agent string `json:"agent"`
	Model string `json:"model,omitempty"`
	Name  string `json:"name,omitempty"`
	Role  string `json:"role,omitempty"`
}

// WorkStep is one thing a WorkProposal does.
type WorkStep struct {
	Action      string   `json:"action"` // retry | review | message | stop | resume | approval
	Session     string   `json:"session,omitempty"`
	Target      string   `json:"target,omitempty"`
	Text        string   `json:"text,omitempty"`
	What        string   `json:"what,omitempty"`
	By          string   `json:"by,omitempty"`
	ApprovalIDs []string `json:"approval_ids,omitempty"`
	Decision    string   `json:"decision,omitempty"`
	// The central control's steps: a team, a goal (Text, Check, Clear),
	// a report to accept, the work merged (Names into Target).
	Team   *TeamPlan `json:"team,omitempty"`
	Check  string    `json:"check,omitempty"`
	Clear  bool      `json:"clear,omitempty"`
	Report string    `json:"report,omitempty"`
	Names  []string  `json:"names,omitempty"`
}

// QueueMark is the secretary's mark on a Needs-You item (its id):
// a triage level (now, today, later) with a note, and a snooze.
type QueueMark struct {
	Item    string    `json:"item"`
	Level   string    `json:"level,omitempty"`
	Note    string    `json:"note,omitempty"`
	Snoozed time.Time `json:"snoozed_until,omitzero"`
	Reason  string    `json:"snooze_reason,omitempty"`
}

// LastHandled is the last thing done with what the secretary proposed.
type LastHandled struct {
	What    string    `json:"what"`
	Outcome string    `json:"outcome"`
	Session string    `json:"session,omitempty"`
	At      time.Time `json:"at"`
}

// MarkOf is the secretary's mark on a Needs-You item, if any.
func (s *Secretary) MarkOf(item string) (QueueMark, bool) {
	if s == nil {
		return QueueMark{}, false
	}
	for _, m := range s.Marks {
		if m.Item == item {
			return m, true
		}
	}
	return QueueMark{}, false
}

// Snoozed: the secretary folded the item away until a time still to come.
func (m QueueMark) SnoozedNow() bool { return !m.Snoozed.IsZero() && time.Now().Before(m.Snoozed) }

// The three parts of the secretary's answer (its brief, docs/REPORT-
// 秘书范围-0.0.22.md): what it handled, what waits for the person's yes,
// what needs the person.
const (
	PartHandled = "handled"
	PartConfirm = "confirm"
	PartNeeds   = "needs"
)

// SecretaryPart is one part of its answer: its lines.
type SecretaryPart struct {
	Kind  string
	Lines []string
}

// partHeads are the headings it writes (zh as asked, en and loose forms
// read too).
var partHeads = map[string]string{
	"已处理": PartHandled, "handled": PartHandled, "done": PartHandled,
	"待你确认": PartConfirm, "待确认": PartConfirm, "to confirm": PartConfirm, "for you to confirm": PartConfirm,
	"需要你": PartNeeds, "needs you": PartNeeds,
}

// SecretaryParts reads its answer's three parts, in order; ok is false
// when the text has none of the headings (an answer of another shape).
// A part with only "无" or "none" has no lines.
func SecretaryParts(text string) (parts []SecretaryPart, ok bool) {
	cur := -1
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		head := strings.ToLower(strings.Trim(t, "#*:：_ "))
		if kind, isHead := partHeads[head]; isHead {
			parts = append(parts, SecretaryPart{Kind: kind})
			cur = len(parts) - 1
			continue
		}
		if cur < 0 || t == "" {
			continue
		}
		t = strings.TrimSpace(strings.TrimLeft(t, "-*•"))
		switch strings.ToLower(t) {
		case "无", "none", "—", "-", "nothing":
			continue
		}
		parts[cur].Lines = append(parts[cur].Lines, t)
	}
	return parts, len(parts) > 0
}

// PlanProposal mirrors secretary.PlanProposal: a create, change or delete of
// a plan (an event or a rule) the secretary proposes.
type PlanProposal struct {
	ID      string    `json:"id"`
	Op      string    `json:"op"`   // create | change | delete
	Kind    string    `json:"kind"` // event | rule
	Target  string    `json:"target,omitempty"`
	Title   string    `json:"title"`
	At      time.Time `json:"at,omitzero"`
	Cron    string    `json:"cron,omitempty"`
	TZ      string    `json:"tz,omitempty"`
	Project string    `json:"project,omitempty"`
	Agent   string    `json:"agent,omitempty"`
	AgentID string    `json:"agent_id,omitempty"`
	Changes []string  `json:"changes,omitempty"`
	Reason  string    `json:"reason,omitempty"`
	Created time.Time `json:"created"`
	Stale   bool      `json:"stale,omitempty"`
	Error   string    `json:"error,omitempty"`
	// Payload is the event or rule it writes; ProposedBy who proposed it
	// (ProposedBySecretary, ProposedByPersonQuick).
	Payload    json.RawMessage `json:"payload,omitempty"`
	ProposedBy string          `json:"proposed_by,omitempty"`
}

// SecretaryAction is a proposal for the person to carry out.
type SecretaryAction struct {
	ID          string    `json:"id"`
	Action      string    `json:"action"`
	ApprovalIDs []string  `json:"approval_ids,omitempty"`
	Decision    string    `json:"decision,omitempty"`
	Session     string    `json:"session,omitempty"`
	Target      string    `json:"target,omitempty"`
	Text        string    `json:"text,omitempty"`
	Reason      string    `json:"reason"`
	Created     time.Time `json:"created"`
	Outcome     string    `json:"outcome,omitempty"`
}

// SecretarySuggestion is the secretary's advice on an approval.
type SecretarySuggestion struct {
	Decision string    `json:"decision"` // allow | reject
	Reason   string    `json:"reason,omitempty"`
	Created  time.Time `json:"created"`
}

// ApprovalRuleProposal is a standing rule the secretary proposes, for the person to
// confirm or dismiss.
type ApprovalRuleProposal struct {
	ID       string    `json:"id"`
	Decision string    `json:"decision"`
	Tool     string    `json:"tool,omitempty"`
	Pattern  string    `json:"pattern,omitempty"`
	Project  string    `json:"project,omitempty"`
	Agent    string    `json:"agent,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Created  time.Time `json:"created"`
}

// NeedsSubscription: the Bot is off and the Hub says the quota pool has
// no subscription account, so it cannot be turned on (SPEC-界面 §8). An
// on Bot stays usable and can always be turned off; an old Hub that does
// not say is never greyed.
func (s *Secretary) NeedsSubscription() bool {
	return s != nil && !s.Enabled && s.Subscription != nil && !*s.Subscription
}

// KeyOnly: only API keys pay for it (billed per token), no subscription.
func (s *Secretary) KeyOnly() bool { return s != nil && s.Billing == "key" }

// Running says whether its conversation is up.
func (s *Secretary) Running() bool {
	if s == nil || s.Session == "" {
		return false
	}
	switch s.Status {
	case "stopped", "exited", "error", "":
		return false
	}
	return true
}

// ---- Live ----

// secretaryWire is GET /v1/secretary.
type secretaryWire struct {
	Secretary
	Suggestions []struct {
		Approval string    `json:"approval"`
		Decision string    `json:"decision"`
		Reason   string    `json:"reason"`
		Created  time.Time `json:"created"`
	} `json:"suggestions"`
}

func (s *secretaryWire) suggestions() map[string]*SecretarySuggestion {
	out := map[string]*SecretarySuggestion{}
	for _, x := range s.Suggestions {
		out[x.Approval] = &SecretarySuggestion{Decision: x.Decision, Reason: x.Reason, Created: x.Created}
	}
	return out
}

func (a *Agentd) secretary(ctx context.Context) (*secretaryWire, error) {
	var out secretaryWire
	if err := a.do(ctx, "GET", "/v1/secretary", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// applySecretary puts the Hub's secretary in w and its suggestions on the
// approvals.
func applySecretary(w *Workspace, sw *secretaryWire) {
	if sw == nil {
		return
	}
	s := sw.Secretary
	w.Secretary = &s
	sugg := sw.suggestions()
	for i := range w.Approvals {
		if x, ok := sugg[w.Approvals[i].ID]; ok {
			w.Approvals[i].Suggestion = x
		}
	}
}

func (l *Live) secretaryCall(ctx context.Context, method, path string, body any) (*Secretary, error) {
	var out secretaryWire
	if err := l.agentd.do(ctx, method, path, body, &out); err != nil {
		return nil, err
	}
	l.wake()
	s := out.Secretary
	return &s, nil
}

func (l *Live) OpenSecretary(ctx context.Context) (*Secretary, error) {
	return l.secretaryCall(ctx, "POST", "/v1/secretary/open", nil)
}

func (l *Live) ResetSecretary(ctx context.Context) (*Secretary, error) {
	return l.secretaryCall(ctx, "POST", "/v1/secretary/reset", nil)
}

func (l *Live) SaveSecretary(ctx context.Context, s SecretarySettings) (*Secretary, error) {
	return l.secretaryCall(ctx, "PUT", "/v1/secretary/settings", s)
}

func (l *Live) SecretarySeen(ctx context.Context) error {
	_, err := l.secretaryCall(ctx, "POST", "/v1/secretary/seen", nil)
	return err
}

// AddGoal gives the Secretary a goal.
func (l *Live) AddGoal(ctx context.Context, in GoalInput) (*SecretaryGoal, error) {
	var out SecretaryGoal
	if err := l.agentd.do(ctx, "POST", "/v1/secretary/goals", in, &out); err != nil {
		return nil, err
	}
	l.wake()
	return &out, nil
}

// PatchGoal is the person's change to a goal: done, dropped, active again.
func (l *Live) PatchGoal(ctx context.Context, id string, p GoalPatch) error {
	err := l.agentd.do(ctx, "PATCH", "/v1/secretary/goals/"+url.PathEscape(id), p, nil)
	l.wake()
	return err
}

func (l *Live) Unsnooze(ctx context.Context, item string) error {
	_, err := l.secretaryCall(ctx, "DELETE", "/v1/secretary/snooze/"+url.PathEscape(item), nil)
	return err
}

// secretaryAgent is the secretary's conversation as an Agent, for its page
// (it is in no list, so not among the workspace's agents).
func (l *Live) secretaryAgent(ctx context.Context, w *Workspace, id string) (Agent, bool) {
	if w.Secretary == nil || w.Secretary.Session != id {
		return Agent{}, false
	}
	s, err := l.agentd.Session(ctx, id)
	if err != nil {
		return Agent{}, false
	}
	name := s.AgentName
	icon := s.Icon
	for _, p := range w.Programs {
		if p.ID == s.Agent {
			name, icon = nonEmpty(name, p.Name), nonEmpty(icon, p.Icon)
		}
	}
	st := mapStatus(s.Status)
	return Agent{ID: s.ID, TaskID: s.ID, Name: Zh("Secretary Bot"), NameSource: "system", Role: RoleSecretary, Program: s.Agent,
		ProgramName: nonEmpty(name, s.Agent), Icon: icon, Model: s.Model, ModelIcon: IconFor(s.Model), Device: l.machine(),
		Effort: s.Effort, Driver: s.Driver, Direct: !s.Gateway, Only: s.Only, Mode: s.PermissionMode, Status: st, Dir: s.Dir,
		Turns: s.Turns, Started: s.Created, Updated: s.Updated, AutoCompact: s.AutoCompact}, true
}

func (l *Live) CompleteSecretaryAction(ctx context.Context, id, outcome string) error {
	return l.agentd.do(ctx, "POST", "/v1/secretary/actions/"+id+"/complete", map[string]string{"outcome": outcome}, nil)
}

// SecretaryPreview is what a one-line view shows of its answer: in three
// parts, what needs the person first, else what waits for a yes, else
// what it handled; any other answer as it is.
func SecretaryPreview(text string) string {
	parts, ok := SecretaryParts(text)
	if !ok {
		return text
	}
	for _, kind := range []string{PartNeeds, PartConfirm, PartHandled} {
		for _, p := range parts {
			if p.Kind == kind && len(p.Lines) > 0 {
				return strings.Join(p.Lines, "\n")
			}
		}
	}
	return text
}
