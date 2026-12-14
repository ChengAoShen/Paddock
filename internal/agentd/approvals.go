package agentd

import (
	"context"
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
	// RoutedTo is the agent the request waits on (its delegate) while the
	// person is not asked; Escalated: that agent sent it on to the person.
	RoutedTo  string `json:"routed_to,omitempty"`
	Escalated bool   `json:"escalated,omitempty"`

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
	Scope string `json:"scope,omitempty"`
	Dir   string `json:"dir,omitempty"`
	Rule  *Rule  `json:"rule,omitempty"`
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

// approvalSvc owns the pending queue, rule store, guard and approval feed.
type approvalSvc struct {
	m *Manager

	mu       sync.Mutex
	pending  map[string]*Approval
	autoSeen map[string]bool // node approvals already checked by the Hub
	rules    atomic.Pointer[RuleStore]
	guard    *Guard
	fd       feed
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
}

func (svc *approvalSvc) removeApproval(id string) {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	delete(svc.pending, id)
}

func (svc *approvalSvc) takeApproval(id string) *Approval {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	a := svc.pending[id]
	delete(svc.pending, id)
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
	d := normDecision(req.Decision)
	if d == acp.AllowAlways || d == acp.RejectAlways {
		decision := "allow"
		if d == acp.RejectAlways {
			decision = "reject"
		}
		switch rs := svc.ruleStore(); {
		case len(a.Danger) > 0:
			d = acp.AllowOnce // a dangerous request is never made a rule
			if decision == "reject" {
				d = acp.RejectOnce
			}
			v.res.Reason = "dangerous: answered once, no rule made"
		case rs != nil:
			meta, _ := svc.m.Session(a.Session)
			var rule Rule
			if req.Rule != nil {
				rule = *req.Rule
				rule.ID, rule.Source, rule.Approval = "", "always", a.ID
				if rule.Decision == "" {
					rule.Decision = decision
				}
			} else {
				var err error
				if rule, err = ruleFor(*a, meta, req.Scope, req.Dir); err != nil {
					return v, err
				}
				rule.Decision = decision
			}
			saved, err := rs.PutRule(rule)
			if err != nil {
				return v, err
			}
			svc.feed(FeedRule, "", saved)
			v.res.Rule = saved.ID
			// Paddock keeps the rule; the agent is answered once so the
			// rule stays the only memory of it (visible, revocable).
			if decision == "allow" {
				d = acp.AllowOnce
			} else {
				d = acp.RejectOnce
			}
		}
	}
	o, ok := acp.PickOption(a.Options, d)
	if !ok {
		return v, fmt.Errorf("no option %q", req.Decision)
	}
	v.outcome = acp.Selected(o.OptionID)
	v.res.Outcome, v.res.OptionID, v.res.Kind = "selected", o.OptionID, o.Kind
	return v, nil
}

// answerRemote answers a node's item: the Hub makes the rule (it has the
// store) and passes the answer, once, to the node.
func (svc *approvalSvc) answerRemote(ctx context.Context, r NodeRouter, id string, req AnswerRequest) error {
	a, ok := svc.approval(id)
	d := normDecision(req.Decision)
	if ok && a.Type == ApprovalPermission && (d == acp.AllowAlways || d == acp.RejectAlways) && len(a.Danger) == 0 {
		if rs := svc.ruleStore(); rs != nil {
			meta, _ := svc.m.Session(a.Session)
			decision := "allow"
			if d == acp.RejectAlways {
				decision = "reject"
			}
			var rule Rule
			if req.Rule != nil {
				rule = *req.Rule
				rule.ID, rule.Source, rule.Approval = "", "always", a.ID
			} else {
				var err error
				if rule, err = ruleFor(a, meta, req.Scope, req.Dir); err != nil {
					return err
				}
			}
			rule.Decision = decision
			saved, err := rs.PutRule(rule)
			if err != nil {
				return err
			}
			svc.feed(FeedRule, "", saved)
			req.RuleID = saved.ID
			req.Decision = acp.AllowOnce
			if decision == "reject" {
				req.Decision = acp.RejectOnce
			}
			req.Scope, req.Rule = "", nil
			if req.By == "" {
				req.By = "user"
			}
		}
	}
	if !ok {
		return fmt.Errorf("no pending approval %s", id)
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

func (m *Manager) approvalDelegate(a Approval) string {
	if router, ok := m.extension().(interface{ ApprovalDelegate(Approval) string }); ok {
		return router.ApprovalDelegate(a)
	}
	return ""
}

// HumanApprovals lists items currently assigned to the person. One an
// agent escalated says so (Escalated).
func (m *Manager) HumanApprovals() []Approval {
	all := m.Approvals()
	human := all[:0]
	esc, _ := m.extension().(interface{ ApprovalEscalated(string) bool })
	for _, approval := range all {
		if m.approvalDelegate(approval) == "" {
			approval.Escalated = esc != nil && esc.ApprovalEscalated(approval.ID)
			human = append(human, approval)
		}
	}
	return human
}

// RoutedApprovals lists items waiting on an agent, not the person, each
// with RoutedTo set.
func (m *Manager) RoutedApprovals() []Approval {
	var out []Approval
	for _, approval := range m.Approvals() {
		if to := m.approvalDelegate(approval); to != "" {
			approval.RoutedTo = to
			out = append(out, approval)
		}
	}
	return out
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
