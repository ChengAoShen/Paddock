package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/acp"
)

// Pending item types: what the person is asked.
const (
	ApprovalPermission = "permission" // may this tool call run?
	ApprovalMode       = "mode"       // may the session switch permission mode (request_mode, Claude Code's ExitPlanMode)?
	ApprovalQuestion   = "question"   // the agent asks something (elicitation, AskUserQuestion, options that are choices)
)

// Approval is a pending item any client may answer: a permission request,
// a mode request or a question. Grouping fields (agent, task, team,
// project, node, kind, read_only) let clients group and batch them.
type Approval struct {
	ID       string                 `json:"id"`
	Session  string                 `json:"session"`
	Type     string                 `json:"type"`
	ToolCall acp.ToolCall           `json:"tool_call"`
	Options  []acp.PermissionOption `json:"options"`
	Created  time.Time              `json:"created"`

	Agent       string `json:"agent,omitempty"`
	AgentName   string `json:"agent_name,omitempty"`
	Node        string `json:"node,omitempty"`
	Project     string `json:"project,omitempty"`
	ProjectName string `json:"project_name,omitempty"`
	Team        string `json:"team,omitempty"`
	Task        string `json:"task,omitempty"`
	TaskTitle   string `json:"task_title,omitempty"`
	Name        string `json:"name,omitempty"` // the session's name in its team
	// PermissionMode is the session's mode when it asked.
	PermissionMode string `json:"permission_mode,omitempty"`

	// Facts: tool, kind, title, command, commands, cwd, paths, urls,
	// read_only.
	Facts
	// Danger lists the guard's hits: such a request is never answered by
	// rules, auto-edit, bypass or batch selectors.
	Danger   []GuardHit   `json:"danger,omitempty"`
	Mode     *ModeRequest `json:"mode_request,omitempty"`
	Question *Question    `json:"question,omitempty"`
	// Assignee is who answers it now: AssigneePerson, or AssigneeAgent
	// (AssigneeID, the agent that delegated the work: a teammate's
	// request; the person may still answer it). Escalated: that agent
	// sent it on to the person. Set when the queue is read (Queue).
	Assignee     string `json:"assignee,omitempty"`
	AssigneeID   string `json:"assignee_id,omitempty"`
	AssigneeName string `json:"assignee_name,omitempty"`
	Escalated    bool   `json:"escalated,omitempty"`
	// Proposal is the whole proposal of a confirm item (ApprovalConfirm),
	// as its owner keeps it (internal/team/secretary queue.go): what every
	// surface shows of it.
	Proposal json.RawMessage `json:"proposal,omitempty"`

	ch  chan verdict
	ext ExternalAnswer // set for items AddExternal queued
}

// Resolution is how a pending item ended (event "resolved").
type Resolution struct {
	ID       string `json:"id"`
	Type     string `json:"type,omitempty"`
	Outcome  string `json:"outcome"` // selected | cancelled | accept | decline (questions)
	OptionID string `json:"option_id,omitempty"`
	Kind     string `json:"kind,omitempty"`
	// Auto is set when Paddock answered by itself; By says why: rule,
	// bypass, auto_edit, plan, auto_approve. A person's answer has By
	// "user" (or "batch").
	Auto   bool   `json:"auto,omitempty"`
	By     string `json:"by,omitempty"`
	Rule   string `json:"rule,omitempty"`   // the rule applied or created ("always")
	Reason string `json:"reason,omitempty"` // a deny reason, or why it was automatic
	// Answers are a question's answers; Mode and Until a granted mode.
	Answers map[string]any `json:"answers,omitempty"`
	Mode    string         `json:"mode,omitempty"`
	Until   *time.Time     `json:"until,omitempty"`
}

// Question is what an agent asks.
type Question struct {
	Message string          `json:"message"`
	Fields  []QuestionField `json:"fields,omitempty"`
	// URL: the agent asks the person to open it (url-mode elicitation).
	URL           string `json:"url,omitempty"`
	ElicitationID string `json:"elicitation_id,omitempty"`
	// Choices: a permission request whose options are the answers; answer
	// with an option id (choice).
	Choices bool `json:"choices,omitempty"`
	// Source: elicitation or permission.
	Source string `json:"source"`
}

// QuestionField is one question of a form.
type QuestionField struct {
	Key      string           `json:"key"`
	Title    string           `json:"title,omitempty"`
	Question string           `json:"question,omitempty"`
	Type     string           `json:"type"` // single | multi | text | boolean | number
	Options  []QuestionOption `json:"options,omitempty"`
	// Other is the key of the free-text field that goes with a choice
	// ("Other": your own answer, or a note on the pick).
	Other    string `json:"other,omitempty"`
	Required bool   `json:"required,omitempty"`
}

// QuestionOption is one choice.
type QuestionOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// AnswerRequest answers a pending item (POST /v1/approvals/{id}).
type AnswerRequest struct {
	// Decision: allow_once / allow_always / reject_once / reject_always,
	// the shorthands allow / always / reject (deny), an option id; for
	// questions accept (default when answers are given) / decline /
	// cancel.
	Decision string `json:"decision"`
	// Reason goes with a rejection: delivered to the agent as a message
	// with its next turn (right away when it is idle).
	Reason string `json:"reason,omitempty"`
	// Scope and Dir say how wide an "always" rule is (command, prefix,
	// tool, dir, url, session); Rule gives the rule outright instead.
	Scope string        `json:"scope,omitempty"`
	Dir   string        `json:"dir,omitempty"`
	Rule  *ApprovalRule `json:"rule,omitempty"`
	// Mode and Duration change what a mode request grants.
	Mode     string `json:"mode,omitempty"`
	Duration string `json:"duration,omitempty"`
	// Answers to a question, by field key: a string (single, text), a
	// list of strings (multi), a bool or a number. Choice / Choices / Text
	// are shorthands for the first field (Text goes to its "Other" box
	// when it is a choice). For a choices question Choice is an option id
	// or name.
	Answers map[string]any `json:"answers,omitempty"`
	Choice  string         `json:"choice,omitempty"`
	Choices []string       `json:"choices,omitempty"`
	Text    string         `json:"text,omitempty"`

	// Set by Paddock itself (the Hub answering a node's request).
	By     string `json:"by,omitempty"`
	RuleID string `json:"rule_id,omitempty"`
}

// verdict is what the waiting request receives.
type verdict struct {
	outcome acp.PermissionOutcome
	elicit  *acp.ElicitationResponse
	res     Resolution
	mode    string
	dur     time.Duration
	// said is what the answerer wrote with the answer, allow or deny: it
	// reaches the agent as a note.
	said string
}

// ApprovalContext is what the team layer knows about a session, for
// grouping and rule scopes.
type ApprovalContext struct {
	Project, ProjectName, Team, Task, TaskTitle, Name string
}

// ApprovalContexter is implemented by an Extension that can describe a
// session's place (project, task, team, name).
type ApprovalContexter interface {
	ApprovalContext(session string) ApprovalContext
}

func (svc *approvalSvc) enrich(a *Approval) {
	if x, ok := svc.m.extension().(ApprovalContexter); ok {
		c := x.ApprovalContext(a.Session)
		a.Project, a.ProjectName, a.Team, a.Task, a.TaskTitle, a.Name = c.Project, c.ProjectName, c.Team, c.Task, c.TaskTitle, c.Name
	}
}

// approvalSvc owns the pending queue, rule store and guard.
type approvalSvc struct {
	m *Manager

	mu       sync.Mutex
	pending  map[string]*Approval
	autoSeen map[string]bool // node approvals already checked by the Hub
	rules    atomic.Pointer[ApprovalRuleStore]
	guard    *Guard
}

func newApprovalSvc(m *Manager) *approvalSvc {
	return &approvalSvc{
		m:        m,
		pending:  map[string]*Approval{},
		autoSeen: map[string]bool{},
		guard:    NewGuard(m.opts.Home),
	}
}

func (svc *approvalSvc) addApproval(a *Approval) {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	svc.pending[a.ID] = a
	svc.m.Changed(ChangeApproval)
}

func (svc *approvalSvc) removeApproval(id string) {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	delete(svc.pending, id)
	svc.m.Changed(ChangeApproval)
}

func (svc *approvalSvc) takeApproval(id string) *Approval {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	a := svc.pending[id]
	delete(svc.pending, id)
	if a != nil {
		svc.m.Changed(ChangeApproval)
	}
	return a
}

func (svc *approvalSvc) Approvals() []Approval {
	svc.mu.Lock()
	out := []Approval{}
	for _, a := range svc.pending {
		out = append(out, *a)
	}
	svc.mu.Unlock()
	if r := svc.m.router(); r != nil {
		for _, a := range r.Approvals() {
			svc.enrich(&a)
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

func (svc *approvalSvc) approval(id string) (Approval, bool) {
	for _, a := range svc.Approvals() {
		if a.ID == id {
			return a, true
		}
	}
	return Approval{}, false
}

func (svc *approvalSvc) Answer(ctx context.Context, id, decision string) error {
	return svc.AnswerWith(ctx, id, AnswerRequest{Decision: decision})
}

// NormalizeDecision reads an answer in the one set of words every answerer
// uses: allow / always / reject (deny) and their aliases become ACP's
// allow_once / allow_always / reject_once / reject_always; anything else
// (an option id, accept, decline) is kept.
func NormalizeDecision(d string) string { return normDecision(d) }

func normDecision(d string) string {
	switch strings.ToLower(strings.TrimSpace(d)) {
	case "allow", "yes", "once", "y", "approve", "ok":
		return acp.AllowOnce
	case "always", "a", "allow_always":
		return acp.AllowAlways
	case "reject", "no", "deny", "n", "never":
		return acp.RejectOnce
	case "reject_always":
		return acp.RejectAlways
	}
	return d
}

func isReject(d string) bool { return strings.HasPrefix(normDecision(d), "reject") }

func (svc *approvalSvc) AnswerWith(ctx context.Context, id string, req AnswerRequest) error {
	if r := svc.m.remote(id); r != nil {
		return svc.answerRemote(ctx, r, id, req)
	}
	a := svc.takeApproval(id)
	if a == nil {
		return fmt.Errorf("no pending approval %s", id)
	}
	if a.ext != nil {
		return svc.answerExternal(ctx, a, req)
	}
	v, err := svc.verdictFor(a, req)
	if err != nil {
		svc.addApproval(a)
		return err
	}
	a.ch <- v
	return nil
}

// verdictFor turns an answer into what the waiting request returns,
// creating the rule an "always" answer stands for.
func (svc *approvalSvc) verdictFor(a *Approval, req AnswerRequest) (verdict, error) {
	by := req.By
	if by == "" {
		by = "user"
	}
	v := verdict{res: Resolution{ID: a.ID, Type: a.Type, By: by, Rule: req.RuleID, Auto: req.RuleID != "" || (by != "user" && by != "batch")}}
	v.said = strings.TrimSpace(req.Reason)
	if isReject(req.Decision) {
		v.res.Reason = v.said
	}
	switch a.Type {
	case ApprovalQuestion:
		return questionVerdict(a, req, v)
	case ApprovalMode:
		return svc.m.modeVerdict(a, req, v)
	}
	d, rule, why, err := svc.always(*a, req)
	if err != nil {
		return v, err
	}
	if rule != "" {
		v.res.Rule = rule
	}
	if why != "" {
		v.res.Reason = why
	}
	o, ok := acp.PickOption(a.Options, d)
	if !ok {
		return v, fmt.Errorf("no option %q", req.Decision)
	}
	v.outcome = acp.Selected(o.OptionID)
	v.res.Outcome, v.res.OptionID, v.res.Kind = "selected", o.OptionID, o.Kind
	return v, nil
}

// always is the one place an answer to a permission request is read: an
// "always" answer becomes a rule Paddock keeps (on the Hub, which has the
// store) and the request is answered once, so the rule stays the only
// memory of it (visible, revocable). It returns the decision to pass on
// (normalized), the rule made and, when no rule could be made, why. A
// dangerous request is never made a rule.
func (svc *approvalSvc) always(a Approval, req AnswerRequest) (d, rule, why string, err error) {
	d = normDecision(req.Decision)
	if a.Type != ApprovalPermission && a.Type != "" || d != acp.AllowAlways && d != acp.RejectAlways {
		return d, "", "", nil
	}
	decision, once := "allow", acp.AllowOnce
	if d == acp.RejectAlways {
		decision, once = "reject", acp.RejectOnce
	}
	if len(a.Danger) > 0 {
		return once, "", "dangerous: answered once, no rule made", nil
	}
	rs := svc.ruleStore()
	if rs == nil {
		return d, "", "", nil // a node without the store: the agent keeps it
	}
	meta, _ := svc.m.Session(a.Session)
	var x ApprovalRule
	if req.Rule != nil {
		x = *req.Rule
		x.ID, x.Source, x.Approval = "", "always", a.ID
	} else if x, err = ruleFor(a, meta, req.Scope, req.Dir); err != nil {
		return d, "", "", err
	}
	x.Decision = decision
	saved, err := rs.PutApprovalRule(x)
	if err != nil {
		return d, "", "", err
	}
	if decision == "reject" {
		svc.m.rulesChanged() // rulecheck.go
	}
	return once, saved.ID, "", nil
}

// answerRemote answers a node's item: the Hub makes the rule (always) and
// passes the answer, once, to the node.
func (svc *approvalSvc) answerRemote(ctx context.Context, r NodeRouter, id string, req AnswerRequest) error {
	a, ok := svc.approval(id)
	if !ok {
		return fmt.Errorf("no pending approval %s", id)
	}
	if a.Type == ApprovalPermission {
		d, rule, _, err := svc.always(a, req)
		if err != nil {
			return err
		}
		if rule != "" {
			req.Decision, req.RuleID, req.Scope, req.Rule = d, rule, "", nil
			if req.By == "" {
				req.By = "user"
			}
		}
	}
	sess, err := svc.m.Session(a.Session)
	if err != nil || sess.Node == "" {
		return fmt.Errorf("no pending approval %s", id)
	}
	api, err := r.API(sess.Node)
	if err != nil {
		return err
	}
	return api.Do(ctx, "POST", "/v1/approvals/"+strings.TrimPrefix(id, sess.Node+"_"), req, nil)
}

// ---- batch ----

// Selector picks pending items for a batch answer; every field set must
// match. ReadOnly picks read-only (or not) requests.

// Approvals lists pending items, oldest first (the Hub's and its nodes').
func (m *Manager) Approvals() []Approval {
	return m.approvalSvc.Approvals()
}

// Answer resolves a pending item with a decision (see AnswerRequest).
func (m *Manager) Answer(ctx context.Context, id, decision string) error {
	return m.approvalSvc.Answer(ctx, id, decision)
}

// AnswerWith resolves a pending item.
func (m *Manager) AnswerWith(ctx context.Context, id string, req AnswerRequest) error {
	return m.approvalSvc.AnswerWith(ctx, id, req)
}

// pendingPermissions snapshots pending local permission requests for a mode change.
func (svc *approvalSvc) pendingPermissions(id string) []*Approval {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	var list []*Approval
	for _, a := range svc.pending {
		if a.Session == id && a.ext == nil && a.Type == ApprovalPermission {
			list = append(list, a)
		}
	}
	return list
}

// takeElicitation claims a pending question that the agent has completed.
func (svc *approvalSvc) takeElicitation(session, elicitation string) *Approval {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	for id, a := range svc.pending {
		if a.Session == session && a.Question != nil && a.Question.ElicitationID == elicitation {
			delete(svc.pending, id)
			svc.m.Changed(ChangeApproval)
			return a
		}
	}
	return nil
}

func (svc *approvalSvc) forgetNodeApproval(id string) {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	delete(svc.autoSeen, id)
}

// Who answers an item (Approval.Assignee).
const (
	AssigneePerson = "person"
	AssigneeAgent  = "agent"
)

// Assigner is implemented by an Extension that hands some items to an
// agent first (the team layer: a teammate's request goes to the agent
// that delegated the work). ApprovalAssignee is that agent's id and
// name, "" for the person; ApprovalEscalated says an agent sent the item
// on to the person.
type Assigner interface {
	ApprovalAssignee(a Approval) (id, name string)
	ApprovalEscalated(id string) bool
}

// Queue is the one approval queue: every pending item, oldest first,
// each saying who answers it now (Assignee).
func (m *Manager) Queue() []Approval {
	all := m.Approvals()
	as, _ := m.extension().(Assigner)
	for i := range all {
		a := &all[i]
		a.Assignee = AssigneePerson
		if as == nil {
			continue
		}
		if id, name := as.ApprovalAssignee(*a); id != "" {
			a.Assignee, a.AssigneeID, a.AssigneeName = AssigneeAgent, id, name
		} else {
			a.Escalated = as.ApprovalEscalated(a.ID)
		}
	}
	return all
}

// HumanApprovals are the items the person answers now: everything that
// counts as "needs you" counts these only.
func (m *Manager) HumanApprovals() []Approval {
	out := []Approval{} // [] when none, as before 0.0.22, never null
	for _, a := range m.Queue() {
		if a.Assignee == AssigneePerson {
			out = append(out, a)
		}
	}
	return out
}

// Who answers (AnswerRequest.By, besides Paddock's own: rule, bypass…).
const (
	ByPerson    = "user"
	ByBatch     = "batch"
	ByDelegator = "delegator"
	// ByGrant: a standing grant the person gave the secretary in Settings
	// confirms one of its proposals.
	ByGrant = "grant"
)

// AnswerPolicy is the one check of who may answer an item, and how:
//   - the person answers anything, an item an agent handles too (they may
//     step in);
//   - the agent that delegated the work (ByDelegator, agent its session
//     id) answers only what is assigned to it, once: allow or deny, never
//     a rule; never a dangerous request, a question or an item that is
//     not a session's;
//   - the secretary answers, once, only a permission request or a
//     question that is not dangerous: never a mode request (and only when
//     the person allows it in Settings, which the team layer checks);
//   - a standing grant (ByGrant) confirms only a proposal of the
//     secretary's (a confirm item) whose every step is of a kind its row
//     of the grants table says may be granted (Grants.Grantable); never
//     a rule, a plan, an approval, and never dismisses. Which kinds the
//     person granted, and how many a day, the team layer checks.
func AnswerPolicy(a Approval, by, agent, decision string) error {
	d := normDecision(decision)
	once := d == acp.AllowOnce || d == acp.RejectOnce || d == "accept" || d == "decline" || d == "cancel"
	switch by {
	case "", ByPerson, ByBatch:
		return nil
	case ByDelegator:
		switch {
		case a.Assignee != AssigneeAgent || a.AssigneeID != agent:
			return errors.New("this approval is not assigned to you")
		case len(a.Danger) > 0 || a.ext != nil || a.Type == ApprovalQuestion:
			return errors.New("only the person answers this one")
		case d != acp.AllowOnce && d != acp.RejectOnce:
			return fmt.Errorf("answer allow or deny (or escalate), not %q", decision)
		}
		return nil
	case ByGrant:
		if a.Type != ApprovalConfirm || a.ext == nil {
			return errors.New("a standing grant confirms only a proposal")
		}
		if strings.ToLower(strings.TrimSpace(decision)) != "confirm" {
			return errors.New("a standing grant only confirms")
		}
		by, kinds := ProposalKinds(a)
		g := GrantsFor(by)
		if len(g.Grantable) == 0 {
			return errors.New("a standing grant covers only the secretary's proposals")
		}
		if len(kinds) == 0 {
			return errors.New("no standing grant covers this kind of proposal")
		}
		for _, k := range kinds {
			if !g.Grantable[k] {
				return fmt.Errorf("no standing grant covers %q: only the person confirms it", k)
			}
		}
		return nil
	}
	if g := GrantsFor(by); g.Answers { // a Bot that answers for the person (the secretary)
		switch {
		case len(a.Danger) > 0:
			return errors.New("refused: Paddock's guard flags this as dangerous; only the person answers it (suggest instead)")
		case a.Type == ApprovalMode || a.Mode != nil:
			return errors.New("refused: a request for another permission mode is the person's to answer")
		case a.ext != nil || a.Type != ApprovalPermission && a.Type != ApprovalQuestion:
			return errors.New("refused: only permission requests and questions are yours to answer")
		case a.Question != nil && a.Question.Source == SourceClaudeCode:
			return errors.New("refused: Claude Code's own question is the person's to answer")
		case !once:
			return errors.New("refused: answer once (allow or reject); rules are the person's")
		}
		return nil
	}
	return fmt.Errorf("unknown answerer %q", by)
}

// ProposalKinds reads a confirm item's proposal: who proposed it and the
// kind of each of its steps (a work proposal's step actions; none for a
// rule or a plan, which no grant covers).
func ProposalKinds(a Approval) (by string, kinds []string) {
	var p struct {
		Type       string `json:"type"`
		ProposedBy string `json:"proposed_by"`
		Work       *struct {
			Steps []struct {
				Action string `json:"action"`
			} `json:"steps"`
		} `json:"work"`
	}
	if json.Unmarshal(a.Proposal, &p) != nil || p.Type != "work" || p.Work == nil {
		return p.ProposedBy, nil
	}
	for _, st := range p.Work.Steps {
		kinds = append(kinds, st.Action)
	}
	return p.ProposedBy, kinds
}

// AnswerAs answers an item as req.By (an agent: agent is its session id)
// after AnswerPolicy allows it.
func (m *Manager) AnswerAs(ctx context.Context, id, agent string, req AnswerRequest) error {
	for _, a := range m.Queue() {
		if a.ID != id {
			continue
		}
		if err := AnswerPolicy(a, req.By, agent, req.Decision); err != nil {
			return err
		}
		return m.AnswerWith(ctx, id, req)
	}
	return fmt.Errorf("no pending approval %s", id)
}

// ApprovalPending distinguishes a live request from a logged automatic decision.
func (m *Manager) ApprovalPending(session, id string) bool {
	if m.remote(session) != nil {
		_, ok := m.approvalSvc.approval(id)
		return ok
	}
	svc := m.approvalSvc
	svc.mu.Lock()
	defer svc.mu.Unlock()
	approval := svc.pending[id]
	return approval != nil && approval.Session == session
}
